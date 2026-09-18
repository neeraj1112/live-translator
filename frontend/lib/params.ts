import type { LanguageTable } from "./types";

// URL settings are deliberately forgiving, because a wrong URL used to fail silently: ?Client=en
// simply fell back to the default language with nothing on screen to say why.
// Keys are case- and separator-insensitive and aliased; values take a code ("ko"), a locale
// ("ko-KR") or a language name ("Korean"). Anything unrecognised is reported on the start screen.
export const PARAM_ALIASES = {
  room: ["room", "r"],
  name: ["name", "n", "who", "me"],
  lang: ["lang", "language", "my", "mine", "from", "speak", "ispeak", "source"],
  partner: ["partner", "client", "other", "otherside", "othersidespeaks", "to", "they", "them", "guest", "target"],
  engine: ["engine"],
  autojoin: ["autojoin", "auto"],
  // sound=1 with autojoin: treat the page load as the user's click so voices play without a tap.
  // Browsers may still block audio until a gesture; meant for kiosks and automated checks.
  sound: ["sound"],
  preview: ["preview"],
  debug: ["debug"],
} as const;

export type ParamKind = keyof typeof PARAM_ALIASES;

const KNOWN_PARAMS = new Set<string>(Object.values(PARAM_ALIASES).flatMap((aliases) => Array.from(aliases)));

/** Normalised key -> the key as written and its value. */
export type UrlParams = ReadonlyMap<string, { key: string; value: string }>;

export function parseParams(search: string | URLSearchParams): UrlParams {
  const qs = typeof search === "string" ? new URLSearchParams(search) : search;
  const map = new Map<string, { key: string; value: string }>();
  for (const [k, v] of qs.entries()) map.set(k.toLowerCase().replace(/[-_\s]/g, ""), { key: k, value: v });
  return map;
}

export function param(params: UrlParams, kind: ParamKind): string | null {
  for (const alias of PARAM_ALIASES[kind]) {
    const hit = params.get(alias);
    if (hit) return hit.value;
  }
  return null;
}

/** Parameters nobody asked for, as "key=value", so they can be listed instead of ignored. */
export function unknownParams(params: UrlParams): string[] {
  return [...params.entries()].filter(([k]) => !KNOWN_PARAMS.has(k)).map(([, v]) => `${v.key}=${v.value}`);
}

/** Resolve "ko" / "KO" / "ko-KR" / "Korean" / "hinglish" to a language code in the table. */
export function resolveLang(langs: LanguageTable, value: string | null | undefined): string | null {
  if (!value) return null;
  const v = String(value).trim().toLowerCase();
  if (langs[v]) return v;
  const short = v.split(/[-_]/)[0];
  if (langs[short]) return short;
  return (
    Object.keys(langs).find((c) =>
      langs[c].name
        .toLowerCase()
        .replace(/\([^)]*\)/g, "")
        .split(/[/,]/)
        .map((s) => s.trim())
        .filter(Boolean)
        .includes(v),
    ) ?? null
  );
}
