// Shared data shapes: the language table, what the server reports about itself, room presence,
// the cards in the feed and the WebSocket protocol frames.

export interface Language {
  name: string;
  group: string;
  /** BCP-47 tag used by browser speech recognition and synthesis (e.g. "hi-IN"). */
  recog: string;
  gtx: string;
  azureStt: string;
  azureVoice: string;
  azureTr?: string;
}

export type LanguageTable = Record<string, Language>;

export type SpeechInfo = { engine: "browser" } | { engine: "azure"; region: string };

export interface ServerInfo {
  speech: SpeechInfo;
  translation: string;
}

/** GET /langs */
export interface LangsResponse {
  languages: LanguageTable;
  translation?: string;
  speech?: SpeechInfo;
}

/** GET /speech/token */
export interface SpeechToken {
  token: string;
  region: string;
  expiresAt: number;
}

/** POST /translate */
export interface TranslateRequest {
  text: string;
  source: string;
  targets: string[];
}

export interface TranslateResponse {
  provider: string;
  original: string;
  detected: string;
  translations: Record<string, string>;
  ms: number;
}

export interface Participant {
  id: string;
  name: string;
  lang: string;
  partner?: string;
}

/** A base URL the other side can open, supplied by the server (tunnel, LAN https, ...). */
export interface InviteBase {
  kind: string;
  url: string;
  ageMin?: number;
}

/** This tab's identity in the room. */
export interface Me {
  room: string;
  name: string;
  lang: string;
  partner: string;
}

/**
 * One card in the feed. Cards are keyed by id: "pending" and "message" frames for the same id
 * update the same card in place, so live text refines into the final sentence.
 */
export interface ChatMessage {
  id: string;
  fromId: string;
  from: string;
  /** Decided when the card is created and kept afterwards, even if this tab reconnects with a new id. */
  mine: boolean;
  declaredLang?: string;
  sourceLang?: string;
  original: string;
  /** Target languages while the server is still translating; null once a message frame arrived. */
  pendingTargets: string[] | null;
  translations: Record<string, string>;
  error: string | null;
  /** false while the card shows a live (interim) translation: dashed border. */
  isFinal: boolean;
  ms: number | null;
  roundTripMs: number | null;
  provider: string | null;
  /** The translation failed and one automatic retry is on its way. */
  retrying: boolean;
}

// ---------- WebSocket frames (JSON text) ----------

export interface JoinFrame {
  type: "join";
  room: string;
  name: string;
  lang: string;
  partner: string;
}

export interface UtteranceFrame {
  type: "utterance";
  key: string;
  text: string;
  isFinal: boolean;
  clientTs: number;
}

export type ClientFrame = JoinFrame | UtteranceFrame;

export interface WelcomeFrame {
  type: "welcome";
  id: string;
}

export interface PresenceFrame {
  type: "presence";
  room: string;
  participants: Participant[];
  provider: string;
  httpsPort: number | null;
  inviteBases: InviteBase[];
}

export interface PendingFrame {
  type: "pending";
  id: string;
  fromId: string;
  from: string;
  declaredLang: string;
  original: string;
  isFinal: boolean;
  targets: string[];
}

export interface MessageFrame {
  type: "message";
  id: string;
  fromId: string;
  from: string;
  declaredLang: string;
  sourceLang: string;
  original: string;
  translations: Record<string, string> | null;
  /** Set when translation failed; provider may be null then. */
  error: string | null;
  isFinal: boolean;
  ms: number;
  clientTs: number | null;
  provider: string | null;
  ts: number;
}

export type ServerFrame = WelcomeFrame | PresenceFrame | PendingFrame | MessageFrame;
