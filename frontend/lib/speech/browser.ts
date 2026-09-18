import { langName, recogTag } from "../lang";
import type { LanguageTable } from "../types";
import { errorMessage } from "../util";
import type { SpeechEngine } from "./types";

// Web Speech API engine: webkitSpeechRecognition for input, speechSynthesis for output.
// The DOM lib types the result lists but not the recognizer itself, so that part is declared here.
interface WebSpeechRecognitionEvent extends Event {
  readonly resultIndex: number;
  readonly results: SpeechRecognitionResultList;
}

interface WebSpeechRecognitionErrorEvent extends Event {
  readonly error: string;
  readonly message: string;
}

interface WebSpeechRecognition extends EventTarget {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  maxAlternatives: number;
  onstart: ((ev: Event) => void) | null;
  onresult: ((ev: WebSpeechRecognitionEvent) => void) | null;
  onerror: ((ev: WebSpeechRecognitionErrorEvent) => void) | null;
  onend: ((ev: Event) => void) | null;
  start(): void;
  stop(): void;
  abort(): void;
}

type WebSpeechRecognitionCtor = new () => WebSpeechRecognition;

function recognitionCtor(): WebSpeechRecognitionCtor | null {
  if (typeof window === "undefined") return null;
  const w = window as unknown as {
    SpeechRecognition?: WebSpeechRecognitionCtor;
    webkitSpeechRecognition?: WebSpeechRecognitionCtor;
  };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
}

export function makeBrowserEngine(langs: LanguageTable): SpeechEngine {
  const SR = recognitionCtor();
  const TTS = typeof window !== "undefined" && "speechSynthesis" in window ? window.speechSynthesis : null;
  let recog: WebSpeechRecognition | null = null;
  let session = 0;
  const keep: SpeechSynthesisUtterance[] = []; // Chrome drops utterances that get garbage collected

  const voiceTag = (v: SpeechSynthesisVoice) => v.lang.toLowerCase().replace("_", "-");

  function findVoice(lang: string): SpeechSynthesisVoice | null {
    if (!TTS) return null;
    const all = TTS.getVoices();
    if (!all.length) return null;
    const tag = recogTag(langs, lang).toLowerCase();
    const prefix = lang.toLowerCase();
    const list = all.filter((v) => v.lang && voiceTag(v).startsWith(prefix));
    const score = (v: SpeechSynthesisVoice) =>
      (voiceTag(v) === tag ? 5 : 0) +
      (/natural|online/i.test(v.name) ? 3 : 0) +
      (/google/i.test(v.name) ? 2 : 0) +
      (v.localService ? 0 : 1);
    list.sort((a, b) => score(b) - score(a));
    return list[0] ?? null;
  }

  const eng: SpeechEngine = {
    name: "browser",
    label: "browser Web Speech API" + (SR ? "" : " (this browser has no speech recognition)"),
    canRecognize: !!SR,
    canSpeak: !!TTS,
    onVoicesChanged(cb) {
      if (TTS) TTS.onvoiceschanged = cb;
    },
    voiceLabel(lang) {
      const v = findVoice(lang);
      return v ? v.name : null;
    },
    start(lang, h) {
      if (!SR) {
        h.onError("unsupported", "No speech recognition in this browser.");
        h.onEnd();
        return;
      }
      const r = new SR();
      r.lang = recogTag(langs, lang);
      r.continuous = true;
      r.interimResults = true;
      r.maxAlternatives = 1;
      const s = ++session;
      r.onstart = () => h.onStart();
      r.onresult = (ev) => {
        let interim = "";
        let idx = -1;
        for (let i = ev.resultIndex; i < ev.results.length; i++) {
          const res = ev.results[i];
          const t = res[0].transcript.trim();
          if (res.isFinal) {
            if (t) h.onFinal(t, `b${s}-${i}`);
          } else {
            interim += t + " ";
            idx = i;
          }
        }
        interim = interim.trim();
        if (interim) h.onInterim(interim, `b${s}-${idx}`);
        else h.onInterim("", null);
      };
      r.onerror = (ev) => h.onError(ev.error, ev.message || ev.error);
      r.onend = () => {
        if (recog === r) recog = null;
        h.onEnd();
      };
      try {
        r.start();
        recog = r;
      } catch (err) {
        h.onError("start", errorMessage(err));
        h.onEnd();
      }
    },
    stop() {
      const r = recog;
      recog = null;
      if (r) {
        try {
          r.stop();
        } catch {
          /* ignore */
        }
      }
    },
    abort() {
      const r = recog;
      recog = null;
      if (r) {
        try {
          r.abort();
        } catch {
          /* ignore */
        }
      }
    },
    speak(text, lang, h) {
      if (!TTS) {
        h.onError("No speech synthesis in this browser.");
        return;
      }
      if (!TTS.getVoices().length) {
        // Chrome loads the voice list asynchronously; retry once it arrives.
        TTS.addEventListener("voiceschanged", () => eng.speak(text, lang, h), { once: true });
        return;
      }
      const voice = findVoice(lang);
      if (!voice) {
        h.onError(
          `No ${langName(langs, lang)} voice in this browser, so that side is text only. Microsoft Edge has voices for most languages.`,
        );
        return;
      }
      const u = new SpeechSynthesisUtterance(text);
      u.lang = recogTag(langs, lang);
      u.voice = voice;
      u.rate = 1.0;
      const drop = () => {
        const i = keep.indexOf(u);
        if (i >= 0) keep.splice(i, 1);
      };
      u.onstart = () => h.onStart(voice.name);
      u.onend = () => {
        drop();
        h.onEnd();
      };
      u.onerror = (ev) => {
        drop();
        if (ev.error === "interrupted" || ev.error === "canceled") h.onEnd();
        else h.onError(`Voice error: ${ev.error}`);
      };
      keep.push(u);
      try {
        TTS.resume();
      } catch {
        /* ignore */
      }
      TTS.speak(u); // queued, never cancelled: cancel()+speak() drops utterances in Chrome
    },
  };
  return eng;
}
