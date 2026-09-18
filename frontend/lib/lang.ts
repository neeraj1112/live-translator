import type { LanguageTable } from "./types";

/** Display name of a language code, falling back to the code itself. */
export function langName(langs: LanguageTable, code: string | undefined | null): string {
  return (code && langs[code]?.name) || String(code ?? "");
}

/** Locale tag for speech recognition / synthesis, falling back to the bare code. */
export function recogTag(langs: LanguageTable, code: string): string {
  return langs[code]?.recog || code;
}

/** "ko" -> "KO", for the small language badges. */
export function label(code: string | undefined | null): string {
  return String(code ?? "").toUpperCase();
}

/** The other side's language when the URL or the user did not say: Hindi <-> Korean. */
export function defaultPartner(lang: string): string {
  return lang === "ko" ? "hi" : "ko";
}

export function initials(name: string | undefined | null): string {
  return String(name || "?").trim().slice(0, 1).toUpperCase();
}
