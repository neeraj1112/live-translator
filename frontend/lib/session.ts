// Session controller: every piece of imperative state of one browser tab (WebSocket transport,
// speech engine, recognition state machine, TTS queue, cross-tab coordination) behind an
// immutable snapshot. React reads the snapshot through useSyncExternalStore; every mutation
// replaces it. Keeping this in one place keeps the recognition/TTS logic readable instead of
// scattering it across effects.

import { clientLog, fetchLangs, fetchSpeechToken, postTranslate, wsUrl } from "./backend";
import { defaultPartner, label, langName, recogTag } from "./lang";
import { param, parseParams, resolveLang, unknownParams, type UrlParams } from "./params";
import { loadSpeechSdk, makeAzureEngine, type SpeechSdk } from "./speech/azure";
import { makeBrowserEngine } from "./speech/browser";
import type { EngineName, RecognitionHandlers, SpeechEngine } from "./speech/types";
import type {
  ChatMessage,
  ClientFrame,
  InviteBase,
  LanguageTable,
  Me,
  MessageFrame,
  Participant,
  PendingFrame,
  PresenceFrame,
  ServerFrame,
  ServerInfo,
} from "./types";
import { errorMessage } from "./util";

// Send the live (interim) transcript once it has stopped changing for this long,
// instead of waiting for the recognizer to mark it final. Final still follows and refines.
const INTERIM_STABLE_MS = 800;
// After a voice ends, keep discarding recognizer output for this long: the recognizer's final
// for the speaker audio arrives only after its silence timeout (700 ms on Azure).
const MUTE_TAIL_MS = 1000;
const MUTED_TEXT = "voice playing, mic paused…";
const RECONNECT_MIN_MS = 1000;
const RECONNECT_MAX_MS = 10_000;
const BROADCAST_CHANNEL = "live-translator";
const PREVIEW_ID = "preview-me";

export type StatusClass = "" | "ok" | "bad";
export type Screen = "setup" | "call";
export type Panel = "none" | "invite" | "settings";

export interface SetupForm {
  room: string;
  name: string;
  lang: string;
  partner: string;
}

export interface Settings {
  /** Speak what others say, in my language. */
  speak: boolean;
  /** Speak my own translation out loud (feedback). */
  speakOut: boolean;
  /** Translate while I speak (interim captions). */
  liveCaptions: boolean;
  /**
   * Stop the recognizer while a voice plays and start a new session afterwards (the old,
   * safe behaviour: nothing from the speaker can leak into the transcript). Off by default
   * because restarting a session costs 1-3 s on Azure; instead the mic keeps running and
   * results that arrive while a voice plays are discarded.
   */
  pauseMicWhileSpeaking: boolean;
}

export interface SessionState {
  langs: LanguageTable;
  serverInfo: ServerInfo;
  /** Languages loaded and engine chosen: Join is enabled. */
  ready: boolean;
  screen: Screen;
  preview: boolean;
  setup: SetupForm;
  setupNote: string;
  status: { text: string; cls: StatusClass };
  me: Me | null;
  /** Connection id from the server's welcome frame ("preview-me" in preview mode). */
  myId: string | null;
  participants: Participant[];
  /** Ids of other tabs of this app open on this machine. */
  localTabIds: string[];
  roomName: string;
  inviteBases: InviteBase[];
  httpsPort: number | null;
  provider: string;
  engineLabel: string;
  voiceText: string;
  micOn: boolean;
  live: string;
  log: string;
  warn: string;
  langWarn: string;
  soundBanner: boolean;
  panel: Panel;
  settings: Settings;
  messages: ChatMessage[];
}

export const INITIAL_STATE: SessionState = {
  langs: {},
  serverInfo: { speech: { engine: "browser" }, translation: "" },
  ready: false,
  screen: "setup",
  preview: false,
  setup: { room: "demo", name: "", lang: "hi", partner: "ko" },
  setupNote: "",
  status: { text: "not connected", cls: "" },
  me: null,
  myId: null,
  participants: [],
  localTabIds: [],
  roomName: "demo",
  inviteBases: [],
  httpsPort: null,
  provider: "",
  engineLabel: "",
  voiceText: "",
  micOn: false,
  live: "",
  log: "",
  warn: "",
  langWarn: "",
  soundBanner: false,
  panel: "none",
  settings: { speak: true, speakOut: true, liveCaptions: true, pauseMicWhileSpeaking: false },
  messages: [],
};

type BroadcastMsg =
  | { type: "tts"; state: "start" | "end" }
  | { type: "hello"; sid: string; lang: string; room: string }
  | { type: "bye"; sid: string };

interface CurrentUtterance {
  key: string;
  text: string;
  sentText: string;
  finalSent: boolean;
}

type Listener = () => void;

export class Session {
  private state: SessionState = INITIAL_STATE;
  private readonly listeners = new Set<Listener>();
  private readonly params: UrlParams;
  /** Bumped by init()/dispose() so stale async continuations can bail out. */
  private gen = 0;
  private disposed = true;

  // language table and speech engine
  private L: LanguageTable = {};
  private engine: SpeechEngine | null = null;
  private sdk: SpeechSdk | null = null;

  // transport
  private ws: WebSocket | null = null;
  private reconnectTimer: number | null = null;
  private reconnectDelay = RECONNECT_MIN_MS;
  private outbox: ClientFrame[] = []; // utterances typed while reconnecting

  // recognition state machine
  private recognizing = false; // engine session active
  private recogSession = 0; // guards callbacks from an engine that was switched away
  private failStreak = 0; // consecutive recognition failures (stops endless restart loops)
  private cur: CurrentUtterance | null = null;
  private interimTimer: number | null = null;

  // speech output
  private ttsPlaying = false; // this tab is speaking
  private remoteTts = false; // another tab on this machine is speaking (BroadcastChannel)
  private muteUntil = 0; // recognizer results are discarded until this time (tail after a voice ends)
  private soundUnlocked = false; // browsers block audio output until the user interacts once
  private readonly speakQueue: { text: string; lang: string }[] = [];
  private speaking = false;

  // room bookkeeping
  private readonly localTabs = new Map<string, string>(); // connection id -> lang, tabs on THIS machine
  private readonly retried = new Set<string>(); // message ids already retried after a translation error
  private readonly messages = new Map<string, ChatMessage>(); // ordered by first appearance
  private bc: BroadcastChannel | null = null;

  constructor(search: string) {
    this.params = parseParams(search);
  }

  // ---------- store ----------
  getState = (): SessionState => this.state;

  subscribe = (cb: Listener): (() => void) => {
    this.listeners.add(cb);
    return () => {
      this.listeners.delete(cb);
    };
  };

  private set(patch: Partial<SessionState>): void {
    this.state = { ...this.state, ...patch };
    for (const l of this.listeners) l();
  }

  // ---------- lifecycle ----------
  /** Attach to the page and load languages. Client only. Safe to call again after dispose(). */
  init(): void {
    if (typeof window === "undefined") return;
    const gen = ++this.gen;
    this.disposed = false;
    this.set(INITIAL_STATE);
    document.addEventListener("pointerdown", this.unlockOnGesture, { capture: true });
    document.addEventListener("keydown", this.unlockOnGesture, { capture: true });
    window.addEventListener("beforeunload", this.onBeforeUnload);
    if ("BroadcastChannel" in window) {
      this.bc = new BroadcastChannel(BROADCAST_CHANNEL);
      this.bc.onmessage = this.onBroadcast;
    }
    void this.boot(gen);
  }

  dispose(): void {
    this.gen++;
    this.disposed = true;
    document.removeEventListener("pointerdown", this.unlockOnGesture, { capture: true });
    document.removeEventListener("keydown", this.unlockOnGesture, { capture: true });
    window.removeEventListener("beforeunload", this.onBeforeUnload);
    this.onBeforeUnload();
    if (this.bc) {
      this.bc.close();
      this.bc = null;
    }
    this.clearReconnect();
    this.closeSocket();
    this.clearInterimTimer();
    this.recogSession++;
    try {
      this.engine?.abort();
    } catch {
      /* ignore */
    }
    this.recognizing = false;
  }

  private async boot(gen: number): Promise<void> {
    try {
      await this.loadLanguages();
      if (gen !== this.gen) return;
      await this.initEngine();
      if (gen !== this.gen) return;
      const room = param(this.params, "room");
      const name = param(this.params, "name");
      this.set({
        ready: true,
        setup: { ...this.state.setup, room: room ?? this.state.setup.room, name: name ?? this.state.setup.name },
      });
      if (param(this.params, "preview") === "1") {
        this.preview();
        return;
      }
      if (param(this.params, "autojoin") === "1") this.join(param(this.params, "sound") === "1");
    } catch (err) {
      if (gen === this.gen) this.warn("Could not initialise: " + errorMessage(err));
    }
  }

  // ---------- helpers ----------
  private setStatus(text: string, cls: StatusClass): void {
    this.set({ status: { text, cls } });
  }

  private warn(msg: string): void {
    this.set({ warn: msg });
  }

  private note(msg: string): void {
    this.set({ log: msg });
  }

  private name(code: string | undefined | null): string {
    return langName(this.L, code);
  }

  private get me(): Me | null {
    return this.state.me;
  }

  private isMine(fromId: string): boolean {
    return fromId === this.state.myId;
  }

  // Chrome rule: audio output is allowed once the user has clicked or typed anywhere on the page.
  private unlockOnGesture = (): void => {
    this.soundUnlocked = true;
    if (this.state.soundBanner) this.set({ soundBanner: false });
  };

  // Browsers allow the microphone only on https:// or localhost. The server tells us its https port via presence.
  private secureUrl(): string | null {
    const port = this.state.httpsPort;
    if (!port) return null;
    const { hostname, pathname, search } = window.location;
    return `https://${hostname}:${port}${pathname}${search}`;
  }

  private insecureMicWarning(): string {
    const url = this.secureUrl();
    return (
      "Microphone is blocked on http:// addresses other than localhost. " +
      (url
        ? `Open ${url} instead and accept the certificate warning once (Advanced -> Proceed).`
        : 'Use http://localhost on this PC, or enable HTTPS on the server (see the backend README, "Other devices on the LAN").')
    );
  }

  // ---------- languages and URL settings ----------
  private async loadLanguages(): Promise<void> {
    const data = await fetchLangs();
    this.L = data.languages ?? {};
    const serverInfo: ServerInfo = { speech: data.speech ?? { engine: "browser" }, translation: data.translation ?? "" };

    // Apply the URL settings and say out loud what was used and what was not.
    const notes: string[] = [];
    const rawLang = param(this.params, "lang");
    const rawPartner = param(this.params, "partner");
    const lang = resolveLang(this.L, rawLang) ?? "hi";
    let partner = resolveLang(this.L, rawPartner) ?? defaultPartner(lang);
    if (partner === lang) partner = defaultPartner(lang);
    if (rawLang && !resolveLang(this.L, rawLang)) {
      notes.push(`"${rawLang}" is not a language I know, so "I speak" stayed on ${this.name(lang)}.`);
    }
    if (rawPartner && !resolveLang(this.L, rawPartner)) {
      notes.push(`"${rawPartner}" is not a language I know, so "Other side speaks" stayed on ${this.name(partner)}.`);
    }
    const ignored = unknownParams(this.params);
    if (ignored.length) {
      notes.push(`Ignored in the URL: ${ignored.join(", ")}. Use lang= for your language and partner= (or client=) for theirs.`);
    }
    this.set({ langs: this.L, serverInfo, setup: { ...this.state.setup, lang, partner }, setupNote: notes.join(" ") });
  }

  /** Start-screen field edits. Picking my language moves "other side" off it when they collide. */
  setSetup(patch: Partial<SetupForm>): void {
    const next = { ...this.state.setup, ...patch };
    if (patch.lang !== undefined && next.partner === next.lang) next.partner = defaultPartner(next.lang);
    this.set({ setup: next });
  }

  // ---------- speech engine ----------
  private async initEngine(): Promise<void> {
    const forced = (param(this.params, "engine") ?? "").toLowerCase();
    const speech = this.state.serverInfo.speech;
    const wantAzure = forced ? forced === "azure" : speech.engine === "azure";
    let engine: SpeechEngine;
    if (wantAzure) {
      try {
        if (speech.engine !== "azure") throw new Error("the server has no Azure Speech key");
        this.sdk = await loadSpeechSdk();
        engine = this.makeAzure();
      } catch (err) {
        engine = makeBrowserEngine(this.L);
        this.warn("Azure Speech unavailable, using the browser engine: " + errorMessage(err));
        this.diag(`azure engine failed to load: ${errorMessage(err)}`);
      }
    } else {
      engine = makeBrowserEngine(this.L);
    }
    this.useEngine(engine);
  }

  private makeAzure(): SpeechEngine {
    if (!this.sdk) throw new Error("Speech SDK not loaded");
    const speech = this.state.serverInfo.speech;
    return makeAzureEngine(this.sdk, {
      langs: this.L,
      region: speech.engine === "azure" ? speech.region : null,
      fetchToken: fetchSpeechToken,
    });
  }

  private useEngine(engine: SpeechEngine): void {
    this.engine = engine;
    engine.onVoicesChanged(() => this.refreshVoices());
    this.set({ engineLabel: "speech: " + engine.label });
    this.diag(`engine=${engine.name} (${engine.label}) canSpeak=${engine.canSpeak} canRecognize=${engine.canRecognize}`);
  }

  /** One diagnostics line to the server log, tagged with who this tab is. */
  private diag(msg: string): void {
    if (this.state.preview) return;
    const who = `${this.me?.name ?? "-"}/${this.me?.lang ?? "-"}#${(this.state.myId ?? "").slice(-5)}`;
    clientLog(`${who} ${msg}`);
  }

  private switchEngine(to: EngineName, reason: string): void {
    const wasOn = this.state.micOn;
    this.set({ micOn: false });
    this.clearInterimTimer();
    this.flushCurrent(true);
    this.cur = null;
    this.recogSession++; // callbacks of the old engine are ignored from here on
    try {
      this.engine?.abort();
    } catch {
      /* ignore */
    }
    this.recognizing = false;
    const engine = to === "azure" && this.sdk ? this.makeAzure() : makeBrowserEngine(this.L);
    this.useEngine(engine);
    this.warn(`${reason} Switched to ${engine.label}.`);
    this.refreshVoices();
    if (wasOn && engine.canRecognize) {
      this.set({ micOn: true });
      this.startRecognition();
    }
  }

  // ---------- recognition (engine-agnostic) ----------
  // One utterance = one recognizer result key. Live text is sent when stable, then the final
  // text under the same key so the card updates in place.
  private clearInterimTimer(): void {
    if (this.interimTimer !== null) window.clearTimeout(this.interimTimer);
    this.interimTimer = null;
  }

  private flushCurrent(asFinal: boolean): void {
    const cur = this.cur;
    if (!cur || !cur.text) return;
    if (asFinal) {
      if (!cur.finalSent) {
        this.sendUtterance(cur.text, cur.key, true);
        cur.finalSent = true;
        cur.sentText = cur.text;
      }
    } else if (cur.text !== cur.sentText && this.state.settings.liveCaptions) {
      this.sendUtterance(cur.text, cur.key, false);
      cur.sentText = cur.text;
    }
  }

  private listeningText(): string {
    const me = this.me;
    return this.state.micOn && me && this.engine ? `listening (${this.name(me.lang)}, ${this.engine.name})…` : "";
  }

  private makeRecogHandlers(): RecognitionHandlers {
    const s = ++this.recogSession;
    const fresh = () => s === this.recogSession && !this.disposed;
    return {
      onStart: () => {
        if (!fresh()) return;
        this.failStreak = 0;
        this.set({ live: this.listeningText(), warn: "" });
      },
      onInterim: (text, key) => {
        if (!fresh()) return;
        if (this.micMuted()) {
          // A voice is playing (here or in another tab on this PC): whatever the mic hears now
          // is most likely the speaker, so drop it instead of sending it for translation.
          this.dropCurrentUtterance();
          this.set({ live: MUTED_TEXT });
          return;
        }
        if (!text || !key) {
          this.set({ live: this.listeningText() });
          return;
        }
        this.set({ live: "… " + text });
        if (!this.cur || this.cur.key !== key) this.cur = { key, text: "", sentText: "", finalSent: false };
        if (text !== this.cur.text) {
          this.cur.text = text;
          this.clearInterimTimer();
          this.interimTimer = window.setTimeout(() => {
            this.interimTimer = null;
            this.flushCurrent(false);
          }, INTERIM_STABLE_MS);
        }
      },
      onFinal: (text, key) => {
        if (!fresh()) return;
        if (this.micMuted()) {
          this.dropCurrentUtterance();
          return;
        }
        if (!this.cur || this.cur.key !== key) this.cur = { key, text, sentText: "", finalSent: false };
        this.cur.text = text || this.cur.text;
        this.clearInterimTimer();
        this.flushCurrent(true);
        this.cur = null;
        this.set({ live: this.listeningText() });
      },
      onEnd: () => {
        if (!fresh()) return;
        this.recognizing = false;
        this.clearInterimTimer();
        this.flushCurrent(true); // whatever was still live becomes final
        this.cur = null;
        if (this.failStreak >= 3) {
          this.set({ micOn: false });
          this.warn("Speech recognition keeps failing, mic turned off. See the message above, then try again.");
        }
        this.set({ live: this.state.micOn ? "restarting…" : "" });
        this.resumeIfWanted(this.engine?.name === "azure" ? 300 : 50);
      },
      onError: (code, message) => {
        if (!fresh()) return;
        if (code === "no-speech" || code === "aborted") return;
        this.failStreak++;
        const me = this.me;
        if (code === "not-allowed" || code === "service-not-allowed" || /permission|NotAllowedError/i.test(message || "")) {
          this.warn(
            window.isSecureContext
              ? "Microphone permission denied. Allow the mic for this site (icon left of the address bar) and click the mic button again."
              : this.insecureMicWarning(),
          );
          this.set({ micOn: false });
          return;
        }
        if (code === "network") {
          this.warn("Speech recognition needs internet (audio goes to the speech service). Check the connection.");
          return;
        }
        if (code === "language-not-supported") {
          const lang = me?.lang ?? "";
          this.warn(`This browser cannot recognize ${this.name(lang)} (${recogTag(this.L, lang)}). Pick another language above, or type instead.`);
          this.set({ micOn: false });
          return;
        }
        if (code === "token" || (code.startsWith("azure-") && /auth|401|403|token|forbidden/i.test(message || ""))) {
          this.switchEngine("browser", `Azure Speech rejected the session (${message}).`);
          return;
        }
        this.warn(`Speech recognition error (${this.engine?.name ?? "speech"}): ${message}`);
      },
    };
  }

  private startRecognition(): void {
    const me = this.me;
    if (!me || this.recognizing || !this.engine?.canRecognize) return;
    this.recognizing = true;
    this.engine.start(me.lang, this.makeRecogHandlers());
  }

  private abortRecognition(): void {
    if (this.recognizing) this.engine?.abort();
    this.set({ live: "" });
  }

  /** True while a voice plays (this tab or another tab on this PC) and for a short tail after it. */
  private micMuted(): boolean {
    return this.ttsPlaying || this.remoteTts || Date.now() < this.muteUntil;
  }

  /** Forget the utterance in progress so nothing half-heard gets sent when a voice starts. */
  private dropCurrentUtterance(): void {
    this.clearInterimTimer();
    this.cur = null;
  }

  /** A voice starts playing: either stop the recognizer (setting) or keep it running muted. */
  private onVoiceStart(): void {
    if (this.state.settings.pauseMicWhileSpeaking) {
      this.abortRecognition();
      return;
    }
    this.dropCurrentUtterance();
    if (this.recognizing) this.set({ live: MUTED_TEXT });
  }

  /** A voice finished: keep discarding for a moment (the recognizer's final for the speaker
   *  audio arrives after the audio ends), then listen again or restart if it was stopped. */
  private onVoiceEnd(): void {
    this.muteUntil = Date.now() + MUTE_TAIL_MS;
    window.setTimeout(() => {
      if (this.recognizing && !this.micMuted()) this.set({ live: this.listeningText() });
    }, MUTE_TAIL_MS + 50);
    this.resumeIfWanted(400);
  }

  private stopRecognition(): void {
    if (this.recognizing) this.engine?.stop();
    this.set({ live: "" });
  }

  private canResume(): boolean {
    return this.state.micOn && !this.ttsPlaying && !this.remoteTts && !this.recognizing && !this.disposed;
  }

  private resumeIfWanted(delay: number): void {
    if (!this.canResume()) return;
    window.setTimeout(() => {
      if (this.canResume()) this.startRecognition();
    }, delay);
  }

  /** Mic button. */
  toggleMic(): void {
    if (!this.engine?.canRecognize) {
      this.warn("No speech recognition available in this browser/engine.");
      return;
    }
    if (!window.isSecureContext) {
      this.warn(this.insecureMicWarning());
      return;
    }
    const on = !this.state.micOn;
    this.set({ micOn: on });
    if (on) {
      this.failStreak = 0;
      this.startRecognition();
    } else {
      this.stopRecognition();
    }
  }

  // ---------- speech output (engine-agnostic queue, one utterance at a time) ----------
  speak(text: string, lang: string, opts?: { force?: boolean }): void {
    const force = !!opts?.force;
    if (!text || !this.engine?.canSpeak) {
      this.diag(`speak skipped (${lang}): ${!text ? "empty text" : "engine cannot speak"}`);
      return;
    }
    if (!this.soundUnlocked && !force) {
      this.set({ soundBanner: true });
      this.note("Sound is locked until you click once in this tab (browser rule).");
      this.diag(`speak skipped (${lang}): sound locked, no click yet`);
      return;
    }
    this.soundUnlocked = true;
    this.speakQueue.push({ text, lang });
    this.pumpSpeech();
  }

  private pumpSpeech(): void {
    if (this.speaking || !this.engine) return;
    const item = this.speakQueue.shift();
    if (!item) return;
    this.speaking = true;
    let done = false;
    const finish = () => {
      if (done) return;
      done = true;
      this.speaking = false;
      this.ttsPlaying = false;
      this.broadcast({ type: "tts", state: "end" });
      this.onVoiceEnd();
      this.pumpSpeech();
    };
    const startedAt = Date.now();
    this.diag(`tts request ${item.lang} ${item.text.length} chars`);
    this.engine.speak(item.text, item.lang, {
      onStart: (voiceName) => {
        this.ttsPlaying = true;
        this.broadcast({ type: "tts", state: "start" });
        this.onVoiceStart(); // do not transcribe our own speaker output
        this.note(`speaking ${label(item.lang)} with ${voiceName}…`);
        this.diag(`tts start ${item.lang} ${voiceName} after ${Date.now() - startedAt}ms`);
      },
      onEnd: () => {
        this.note("");
        this.diag(`tts end ${item.lang} after ${Date.now() - startedAt}ms`);
        finish();
      },
      onError: (msg) => {
        this.note(msg);
        this.diag(`tts error ${item.lang}: ${msg}`);
        finish();
      },
    });
    // Watchdog: an engine that never reports start or end would otherwise block every later
    // sentence for good. Allow generous time for the audio itself (Korean/Japanese speak slowly).
    const maxMs = 15_000 + item.text.length * 150;
    window.setTimeout(() => {
      if (done) return;
      this.diag(`tts watchdog ${item.lang}: no ${this.ttsPlaying ? "end" : "start"} after ${maxMs}ms, releasing queue`);
      finish();
    }, maxMs);
  }

  private refreshVoices(): void {
    const me = this.me;
    const engine = this.engine;
    if (!me || !engine) return;
    const parts = [me.lang, me.partner].map((l) => `${label(l)}: ${engine.voiceLabel(l) ?? "none"}`);
    this.set({ voiceText: "voices · " + parts.join(" · ") });
  }

  /** Test the whole chain: the server translates a sentence into both languages, then we speak both. */
  async testVoices(): Promise<void> {
    const me = this.me;
    if (!me) return;
    this.soundUnlocked = true;
    this.set({ soundBanner: false });
    this.refreshVoices();
    this.note("testing voices…");
    try {
      const r = await postTranslate({ text: "Hello, the voice is working.", source: "en", targets: [me.lang, me.partner] });
      const t = r.translations ?? {};
      if (me.lang === "en" || me.partner === "en") this.speak("Hello, the voice is working.", "en", { force: true });
      for (const l of [me.lang, me.partner]) if (t[l]) this.speak(t[l], l, { force: true });
    } catch (err) {
      this.warn("Voice test failed: " + errorMessage(err));
    }
  }

  // ---------- transport ----------
  private connect(): void {
    this.clearReconnect();
    if (this.disposed || !this.me) return;
    let ws: WebSocket;
    try {
      ws = new WebSocket(wsUrl());
    } catch {
      this.setStatus("disconnected, reconnecting…", "bad");
      this.scheduleReconnect();
      return;
    }
    this.ws = ws;
    ws.onopen = () => {
      if (this.ws !== ws) return;
      this.reconnectDelay = RECONNECT_MIN_MS;
      this.sendJoin();
      this.setConnectedStatus();
      for (const frame of this.outbox.splice(0)) this.send(frame);
    };
    ws.onmessage = (ev: MessageEvent) => {
      if (this.ws !== ws) return;
      this.onFrame(ev.data);
    };
    ws.onclose = () => {
      if (this.ws !== ws) return;
      this.ws = null;
      this.setStatus("disconnected, reconnecting…", "bad");
      this.scheduleReconnect();
    };
    ws.onerror = () => {
      /* close follows */
    };
  }

  private scheduleReconnect(): void {
    if (this.disposed) return;
    this.clearReconnect();
    const delay = this.reconnectDelay;
    this.reconnectDelay = Math.min(this.reconnectDelay * 2, RECONNECT_MAX_MS);
    this.reconnectTimer = window.setTimeout(() => {
      this.reconnectTimer = null;
      this.connect();
    }, delay);
  }

  private clearReconnect(): void {
    if (this.reconnectTimer !== null) window.clearTimeout(this.reconnectTimer);
    this.reconnectTimer = null;
  }

  private closeSocket(): void {
    const ws = this.ws;
    this.ws = null;
    if (!ws) return;
    ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
    try {
      ws.close();
    } catch {
      /* ignore */
    }
  }

  private send(frame: ClientFrame): void {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify(frame));
    } else if (frame.type === "utterance") {
      this.outbox.push(frame); // delivered after the reconnect
    }
  }

  private sendJoin(): void {
    const me = this.me;
    if (!me) return;
    this.send({ type: "join", room: me.room, name: me.name, lang: me.lang, partner: me.partner });
  }

  private setConnectedStatus(): void {
    const me = this.me;
    if (!me) return;
    this.setStatus(`connected · ${me.name} · speaks ${this.name(me.lang)} · other side ${this.name(me.partner)}`, "ok");
  }

  private onFrame(raw: unknown): void {
    if (typeof raw !== "string") return;
    let frame: ServerFrame;
    try {
      frame = JSON.parse(raw) as ServerFrame;
    } catch {
      return;
    }
    if (!frame || typeof frame !== "object") return;
    switch (frame.type) {
      case "welcome":
        this.onWelcome(frame.id);
        break;
      case "presence":
        this.onPresence(frame);
        break;
      case "pending":
        this.onPending(frame);
        break;
      case "message":
        this.onMessage(frame);
        break;
      default:
        break;
    }
  }

  private onWelcome(id: string): void {
    const old = this.state.myId;
    if (old && old !== id) this.broadcast({ type: "bye", sid: old }); // reconnected under a new id
    this.set({ myId: id });
    this.announce();
  }

  private onPresence(p: PresenceFrame): void {
    const me = this.me;
    if (!me) return;
    const participants = p.participants ?? [];
    const langs = [...new Set(participants.map((x) => x.lang))];
    const langWarn =
      langs.length > 1
        ? ""
        : `You are the only ${this.name(langs[0])} speaker here, so your words are translated to ${this.name(me.partner)} and this tab speaks them. Use the Invite button above to send the other side a link that puts them in this room.`;
    this.set({
      participants,
      httpsPort: p.httpsPort ?? null,
      inviteBases: p.inviteBases ?? [],
      roomName: p.room || me.room,
      provider: "translation: " + (p.provider ?? ""),
      langWarn,
    });
    if (!window.isSecureContext && this.engine?.canRecognize) this.warn(this.insecureMicWarning());
  }

  // ---------- messaging ----------
  sendUtterance(text: string, key: string | null, isFinal = true): void {
    if (!this.me || this.state.preview || !text || !text.trim()) return;
    this.send({ type: "utterance", key: key ?? "t" + Date.now(), text: text.trim(), isFinal, clientTs: Date.now() });
  }

  private putMessage(item: ChatMessage): void {
    this.messages.set(item.id, item);
    this.set({ messages: [...this.messages.values()] });
  }

  private onPending(m: PendingFrame): void {
    const prev = this.messages.get(m.id);
    this.putMessage({
      id: m.id,
      fromId: m.fromId,
      from: m.from,
      mine: prev?.mine ?? this.isMine(m.fromId),
      declaredLang: m.declaredLang,
      sourceLang: undefined,
      original: m.original,
      pendingTargets: m.targets ?? [],
      translations: prev?.translations ?? {},
      error: prev?.error ?? null,
      isFinal: prev?.isFinal ?? true,
      ms: prev?.ms ?? null,
      roundTripMs: prev?.roundTripMs ?? null,
      provider: prev?.provider ?? null,
      retrying: false,
    });
  }

  private onMessage(m: MessageFrame): void {
    const me = this.me;
    if (!me) return;
    const prev = this.messages.get(m.id);
    const mine = prev?.mine ?? this.isMine(m.fromId);
    const translations = m.translations ?? {};
    // The free provider rate-limits bursts. Retry a finished sentence once rather than
    // leaving a red line where the translation should be.
    const canRetry = !!m.error && m.isFinal && mine && !this.retried.has(m.id);
    this.putMessage({
      id: m.id,
      fromId: m.fromId,
      from: m.from,
      mine,
      declaredLang: m.declaredLang,
      sourceLang: m.sourceLang,
      original: m.original,
      pendingTargets: null,
      translations,
      error: m.error ?? null,
      isFinal: m.isFinal,
      ms: typeof m.ms === "number" ? m.ms : null,
      roundTripMs: mine && m.clientTs ? Date.now() - m.clientTs : null,
      provider: m.provider ?? null,
      retrying: canRetry,
    });
    if (canRetry) {
      this.retried.add(m.id);
      const key = String(m.id).split(":").slice(1).join(":");
      window.setTimeout(() => this.sendUtterance(m.original, key, true), 1500);
    }

    if (!m.isFinal) return; // voice only on final text
    const forMe = m.sourceLang !== me.lang ? translations[me.lang] : undefined;
    const outgoing = mine && this.state.settings.speakOut ? this.outgoingSpeakLangs(translations) : [];
    const { speak, speakOut } = this.state.settings;
    this.diag(
      `final ${m.id.slice(-8)} src=${m.sourceLang} mine=${mine} has=[${Object.keys(translations).join(",")}]` +
        ` forMe=${forMe ? "yes" : "no"} speak=${speak} speakOut=${speakOut} outgoing=[${outgoing.join(",")}]` +
        ` unlocked=${this.soundUnlocked} queue=${this.speakQueue.length} speaking=${this.speaking}` +
        (m.error ? ` error=${m.error}` : ""),
    );
    if (forMe && speak) this.speak(forMe, me.lang);
    for (const l of outgoing) this.speak(translations[l], l);
  }

  // Which outgoing translations should THIS tab speak aloud for my own utterance?
  // Languages of people in the room who are not tabs on this machine (they hear it on their side,
  // we hear a copy here as feedback). Alone in the room: my partner language.
  private outgoingSpeakLangs(translations: Record<string, string>): string[] {
    const me = this.me;
    if (!me) return [];
    const { participants, myId } = this.state;
    const remote = participants.filter((p) => p.id !== myId && !this.localTabs.has(p.id));
    let langs = [...new Set(remote.map((p) => p.lang))].filter((l) => l !== me.lang && translations[l]);
    if (!langs.length && !participants.some((p) => p.id !== myId)) {
      langs = translations[me.partner] ? [me.partner] : Object.keys(translations).slice(0, 1);
    }
    return langs;
  }

  // ---------- cross-tab coordination (same laptop demo) ----------
  // Tabs of this app on the same machine tell each other (a) when they play TTS, so nobody
  // transcribes the speaker output, and (b) which language they are, so the sender tab does
  // not also speak a translation that a local receiver tab is about to speak.
  private broadcast(msg: BroadcastMsg): void {
    this.bc?.postMessage(msg);
  }

  private announce(): void {
    const me = this.me;
    const { myId, preview } = this.state;
    if (this.bc && me && myId && !preview) this.broadcast({ type: "hello", sid: myId, lang: me.lang, room: me.room });
  }

  private onBroadcast = (ev: MessageEvent): void => {
    const d = (ev.data ?? {}) as Partial<BroadcastMsg>;
    if (d.type === "tts") {
      if (d.state === "start") {
        this.remoteTts = true;
        this.onVoiceStart();
      } else {
        this.remoteTts = false;
        this.onVoiceEnd();
      }
    } else if (d.type === "hello" && d.sid) {
      const me = this.me;
      if (!me || d.room !== me.room) return;
      const known = this.localTabs.has(d.sid);
      this.localTabs.set(d.sid, d.lang ?? "");
      this.set({ localTabIds: [...this.localTabs.keys()] });
      if (!known) this.announce();
    } else if (d.type === "bye" && d.sid) {
      this.localTabs.delete(d.sid);
      this.set({ localTabIds: [...this.localTabs.keys()] });
    }
  };

  private onBeforeUnload = (): void => {
    const { myId, preview } = this.state;
    if (myId && !preview) this.broadcast({ type: "bye", sid: myId });
  };

  // ---------- room ----------
  join(fromClick: boolean): void {
    const f = this.state.setup;
    const me: Me = {
      room: f.room.trim() || "demo",
      name: f.name.trim() || "Guest",
      lang: f.lang,
      partner: f.partner,
    };
    if (me.partner === me.lang) me.partner = defaultPartner(me.lang);
    if (fromClick) this.soundUnlocked = true;
    this.set({
      me,
      screen: "call",
      roomName: me.room,
      setup: { ...f, lang: me.lang, partner: me.partner },
      soundBanner: !this.soundUnlocked,
    });
    document.title = `${me.name} · ${label(me.lang)}→${label(me.partner)} · Live Translator`;
    this.refreshVoices();
    if (!this.engine?.canRecognize) {
      this.warn("This browser has no speech recognition. Use Chrome/Edge, or configure Azure Speech on the server. Typing still works.");
    }
    this.connect();
  }

  // Language can be changed after joining: re-sending join updates the server's record,
  // and recognition restarts on the new locale.
  applyLangChange(lang: string, partnerIn: string): void {
    const me = this.me;
    if (!me || this.state.preview) return;
    let partner = partnerIn;
    if (partner === lang) partner = defaultPartner(lang);
    const changed = lang !== me.lang || partner !== me.partner;
    const next: Me = { ...me, lang, partner };
    this.set({ me: next, setup: { ...this.state.setup, lang, partner } });
    this.sendJoin();
    this.announce();
    if (this.ws && this.ws.readyState === WebSocket.OPEN) this.setConnectedStatus();
    document.title = `${next.name} · ${label(lang)}→${label(partner)} · Live Translator`;
    this.refreshVoices();
    if (changed) this.note(`You speak ${this.name(lang)}, the other side gets ${this.name(partner)}.`);
    if (this.state.micOn) {
      this.stopRecognition();
      window.setTimeout(() => {
        if (this.state.micOn) this.startRecognition();
      }, 200);
    }
  }

  setSetting<K extends keyof Settings>(key: K, value: Settings[K]): void {
    this.set({ settings: { ...this.state.settings, [key]: value } });
  }

  togglePanel(which: Exclude<Panel, "none">): void {
    this.set({ panel: this.state.panel === which ? "none" : which });
  }

  // ---------- design preview without a server session: /?preview=1 ----------
  private preview(): void {
    const me: Me = { room: "preview", name: "Neeraj", lang: "hi", partner: "ko" };
    this.set({
      preview: true,
      me,
      myId: PREVIEW_ID,
      participants: [
        { id: PREVIEW_ID, name: "Neeraj", lang: "hi" },
        { id: "p2", name: "Client", lang: "ko" },
      ],
      screen: "call",
      roomName: "preview",
      provider: "translation: " + this.state.serverInfo.translation,
    });
    this.refreshVoices();
    this.setStatus("preview · no live session", "ok");
    const now = Date.now();
    const sample = (m: Omit<MessageFrame, "type" | "declaredLang" | "error" | "ts">): MessageFrame => ({
      type: "message",
      declaredLang: m.sourceLang,
      error: null,
      ts: now,
      ...m,
    });
    this.onMessage(
      sample({
        id: "pv1",
        fromId: "p2",
        from: "Client",
        sourceLang: "ko",
        original: "결제 모듈에서 환불 처리가 안 되는 이슈가 있습니다.",
        translations: { hi: "भुगतान मॉड्यूल में रिफंड प्रोसेस नहीं हो रहा है, यह एक issue है।" },
        isFinal: true,
        ms: 412,
        clientTs: null,
        provider: "claude",
      }),
    );
    this.onMessage(
      sample({
        id: "pv2",
        fromId: PREVIEW_ID,
        from: "Neeraj",
        sourceLang: "hi",
        original: "refund API 500 error de raha hai jab payment ID missing ho, kal 11 baje tak fix deploy kar denge",
        translations: { ko: "결제 ID가 누락되면 Refund API에서 500 오류가 발생합니다. 내일 오전 11시까지 수정 사항을 배포하겠습니다." },
        isFinal: true,
        ms: 880,
        clientTs: now - 1300,
        provider: "claude",
      }),
    );
    this.onMessage(
      sample({
        id: "pv3",
        fromId: "p2",
        from: "Client",
        sourceLang: "ko",
        original: "배포는 이번 주 금요일 오후 3시로 예정되어 있습니다.",
        translations: { hi: "डिप्लॉयमेंट इस शुक्रवार दोपहर 3 बजे के लिए तय है।" },
        isFinal: false,
        ms: 210,
        clientTs: null,
        provider: "claude",
      }),
    );
    if (param(this.params, "debug") === "1") window.setTimeout(() => this.layoutDebug(), 300);
  }

  // Layout debug: list elements wider than the viewport (used with headless --dump-dom).
  private layoutDebug(): void {
    const vw = window.innerWidth;
    const wide = Array.from(document.querySelectorAll<HTMLElement>("body *"))
      .map((el) => ({ el, r: el.getBoundingClientRect() }))
      .filter((x) => x.r.right > vw + 1 || x.r.width > vw + 1)
      .slice(0, 12)
      .map((x) => {
        const cls = typeof x.el.className === "string" && x.el.className.trim() ? "." + x.el.className.trim().split(/\s+/).join(".") : "";
        return `${x.el.tagName.toLowerCase()}${x.el.id ? "#" + x.el.id : ""}${cls} w=${Math.round(x.r.width)} right=${Math.round(x.r.right)}`;
      });
    const feed = document.getElementById("feed");
    const first = document.querySelector<HTMLElement>(".msg");
    const fr = first ? first.getBoundingClientRect() : null;
    this.note(
      `DEBUG vw=${vw} vh=${window.innerHeight} scrollW=${document.documentElement.scrollWidth} msgs=${document.querySelectorAll(".msg").length} ` +
        (feed ? `feed h=${feed.clientHeight} scrollH=${feed.scrollHeight} top=${Math.round(feed.getBoundingClientRect().top)} ` : "no #feed ") +
        (first && fr
          ? `first top=${Math.round(fr.top)} h=${Math.round(fr.height)} opacity=${getComputedStyle(first).opacity} display=${getComputedStyle(first).display}`
          : "no .msg") +
        ` :: ${wide.join(" | ") || "no overflow"}`,
    );
  }
}
