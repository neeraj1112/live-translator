import { langName } from "../lang";
import type { LanguageTable, SpeechToken } from "../types";
import { errorMessage } from "../util";
import type { SpeechEngine } from "./types";

// Azure Speech engine. The SDK is loaded on demand (dynamic import) only when this engine is
// selected, so it stays out of the initial bundle and off the server.
export type SpeechSdk = typeof import("microsoft-cognitiveservices-speech-sdk");

export function loadSpeechSdk(): Promise<SpeechSdk> {
  return import("microsoft-cognitiveservices-speech-sdk");
}

export interface AzureEngineOptions {
  langs: LanguageTable;
  /** Region reported by the server, for the engine label only. */
  region: string | null;
  fetchToken: () => Promise<SpeechToken>;
}

const TOKEN_REFRESH_MS = 8 * 60 * 1000;

export function makeAzureEngine(SDK: SpeechSdk, { langs, region, fetchToken }: AzureEngineOptions): SpeechEngine {
  type Recognizer = InstanceType<SpeechSdk["SpeechRecognizer"]>;
  type Synthesizer = InstanceType<SpeechSdk["SpeechSynthesizer"]>;

  let recog: Recognizer | null = null;
  const enders = new WeakMap<Recognizer, () => void>(); // recognizer -> "session is over" callback
  let session = 0;
  let refreshTimer: number | null = null;
  let tokenCache: SpeechToken | null = null;

  async function token(force = false): Promise<SpeechToken> {
    if (!force && tokenCache && Date.now() < tokenCache.expiresAt - 90_000) return tokenCache;
    tokenCache = await fetchToken();
    return tokenCache;
  }

  // Candidate locales for continuous language identification: my language plus the English
  // that gets mixed into it (Hinglish). English speakers get Hindi as the second candidate.
  function candidates(lang: string): string[] {
    const info = langs[lang];
    const loc = info?.azureStt || lang;
    if (lang === "en") return [loc, "hi-IN"];
    return [loc, info?.group === "India" ? "en-IN" : "en-US"];
  }

  function closeQuietly(obj: { close(): void } | null) {
    if (!obj) return;
    try {
      obj.close();
    } catch {
      /* ignore */
    }
  }

  const eng: SpeechEngine = {
    name: "azure",
    label: `Azure Speech (${region || "azure"})`,
    canRecognize: true,
    canSpeak: true,
    onVoicesChanged() {
      /* fixed voice table */
    },
    voiceLabel(lang) {
      return langs[lang]?.azureVoice || null;
    },
    start(lang, h) {
      let ended = false;
      const end = () => {
        if (ended) return;
        ended = true;
        if (refreshTimer !== null) window.clearInterval(refreshTimer);
        refreshTimer = null;
        h.onEnd();
      };
      token()
        .then(({ token: tok, region: reg }) => {
          const cfg = SDK.SpeechConfig.fromAuthorizationToken(tok, reg);
          cfg.setProperty(SDK.PropertyId.SpeechServiceConnection_LanguageIdMode, "Continuous");
          cfg.setProperty(SDK.PropertyId.Speech_SegmentationSilenceTimeoutMs, "700"); // snappier finals
          const auto = SDK.AutoDetectSourceLanguageConfig.fromLanguages(candidates(lang));
          const audio = SDK.AudioConfig.fromDefaultMicrophoneInput();
          const r = SDK.SpeechRecognizer.FromConfig(cfg, auto, audio);
          const s = ++session;
          let n = 0;
          r.recognizing = (_, e) => {
            if (e.result && e.result.text) h.onInterim(e.result.text, `a${s}-${n}`);
          };
          r.recognized = (_, e) => {
            if (!e.result) return;
            if (e.result.reason === SDK.ResultReason.RecognizedSpeech && e.result.text) {
              h.onFinal(e.result.text, `a${s}-${n}`);
              n++;
            } else if (e.result.reason === SDK.ResultReason.NoMatch) {
              h.onInterim("", null);
            }
          };
          r.canceled = (_, e) => {
            if (e.reason === SDK.CancellationReason.Error) {
              h.onError(`azure-${e.errorCode}`, e.errorDetails || "recognition canceled");
            }
          };
          r.sessionStopped = () => {
            if (recog === r) recog = null;
            closeQuietly(r);
            end();
          };
          r.startContinuousRecognitionAsync(
            () => h.onStart(),
            (err) => {
              h.onError("start", String(err));
              end();
            },
          );
          recog = r;
          enders.set(r, end);
          refreshTimer = window.setInterval(() => {
            token(true)
              .then((t) => {
                if (recog) recog.authorizationToken = t.token;
              })
              .catch(() => {
                /* next tick */
              });
          }, TOKEN_REFRESH_MS);
        })
        .catch((err: unknown) => {
          h.onError("token", errorMessage(err));
          end();
        });
    },
    stop() {
      const r = recog;
      recog = null;
      if (!r) return;
      const end = enders.get(r) ?? (() => undefined);
      r.stopContinuousRecognitionAsync(
        () => {
          /* sessionStopped follows */
        },
        () => {
          closeQuietly(r);
          end();
        },
      );
      window.setTimeout(end, 3000); // safety: never leave the app waiting for sessionStopped
    },
    abort() {
      eng.stop();
    },
    speak(text, lang, h) {
      const voice = eng.voiceLabel(lang);
      if (!voice) {
        h.onError(`No Azure voice configured for ${langName(langs, lang)}.`);
        return;
      }
      token()
        .then(({ token: tok, region: reg }) => {
          const cfg = SDK.SpeechConfig.fromAuthorizationToken(tok, reg);
          cfg.speechSynthesisVoiceName = voice;
          const player = new SDK.SpeakerAudioDestination();
          let started = false;
          let done = false;
          let synth: Synthesizer | null = null;
          const finish = () => {
            if (done) return;
            done = true;
            closeQuietly(synth);
            h.onEnd();
          };
          player.onAudioStart = () => {
            started = true;
            h.onStart(voice);
          };
          player.onAudioEnd = finish;
          synth = new SDK.SpeechSynthesizer(cfg, SDK.AudioConfig.fromSpeakerOutput(player));
          synth.speakTextAsync(
            text,
            (result) => {
              if (result.reason === SDK.ResultReason.Canceled) {
                const d = SDK.CancellationDetails.fromResult(result);
                done = true;
                closeQuietly(synth);
                h.onError(`Azure voice ${voice}: ${d.errorDetails || "canceled"}`);
              } else if (!result.audioData || result.audioData.byteLength === 0) {
                finish();
              } else {
                // The player's onAudioEnd is not always delivered. The synthesized audio is
                // 24 kHz 16-bit mono PCM (48 000 bytes/s), so its length tells us when playback
                // must be over; finish then if the player has not said so itself.
                const durationMs = (result.audioData.byteLength / 48_000) * 1000;
                window.setTimeout(finish, durationMs + 1500);
                window.setTimeout(() => {
                  if (!started) finish(); // audio never started: do not block the queue
                }, 10_000);
              }
            },
            (err) => {
              done = true;
              closeQuietly(synth);
              h.onError(String(err));
            },
          );
        })
        .catch((err: unknown) => h.onError(errorMessage(err)));
    },
  };
  // Warm the token now: the first voice otherwise pays the token round trip before it starts.
  void token().catch(() => undefined);
  return eng;
}
