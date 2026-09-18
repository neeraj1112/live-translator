// Two speech engines behind one small interface:
//   browser : Web Speech API (webkitSpeechRecognition + speechSynthesis). Chrome/Edge only.
//   azure   : Azure Speech SDK. Streaming recognition with continuous language identification
//             (Hindi/English code-switching), neural voices for every language, any browser.
//             Tokens come from /speech/token; the key never reaches the page.
//
// Interface:
//   name, label, canRecognize, canSpeak
//   onVoicesChanged(cb)
//   voiceLabel(lang)        -> voice name or null (null = this engine cannot speak that language)
//   start(lang, h)          h.onStart(), h.onInterim(text, key), h.onFinal(text, key), h.onEnd(), h.onError(code, message)
//   stop() / abort()        both end with h.onEnd()
//   speak(text, lang, h)    h.onStart(voiceName), h.onEnd(), h.onError(message)   (one utterance at a time)

export type EngineName = "browser" | "azure";

export interface RecognitionHandlers {
  onStart(): void;
  /** One utterance = one result key. Empty text with a null key clears the live line. */
  onInterim(text: string, key: string | null): void;
  onFinal(text: string, key: string): void;
  onEnd(): void;
  onError(code: string, message: string): void;
}

export interface SpeakHandlers {
  onStart(voiceName: string): void;
  onEnd(): void;
  onError(message: string): void;
}

export interface SpeechEngine {
  readonly name: EngineName;
  readonly label: string;
  readonly canRecognize: boolean;
  readonly canSpeak: boolean;
  onVoicesChanged(cb: () => void): void;
  voiceLabel(lang: string): string | null;
  start(lang: string, h: RecognitionHandlers): void;
  stop(): void;
  abort(): void;
  speak(text: string, lang: string, h: SpeakHandlers): void;
}
