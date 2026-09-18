import type { LangsResponse, SpeechToken, TranslateRequest, TranslateResponse } from "./types";

/**
 * Base URL of the Go backend. NEXT_PUBLIC_BACKEND_URL during development (the Next dev server runs
 * on another port); otherwise the page's own origin, because in production the Go server serves
 * the static export itself.
 */
export function backendUrl(): string {
  const env = process.env.NEXT_PUBLIC_BACKEND_URL;
  if (env) return env.replace(/\/+$/, "");
  if (typeof window !== "undefined") return window.location.origin;
  return "";
}

/** ws(s):// URL of the realtime endpoint, derived from the backend base URL. */
export function wsUrl(): string {
  return backendUrl().replace(/^http(s?):/i, "ws$1:") + "/ws";
}

export async function fetchLangs(): Promise<LangsResponse> {
  const res = await fetch(`${backendUrl()}/langs`);
  if (!res.ok) throw new Error(`/langs HTTP ${res.status}`);
  return (await res.json()) as LangsResponse;
}

export async function postTranslate(body: TranslateRequest): Promise<TranslateResponse> {
  const res = await fetch(`${backendUrl()}/translate`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const data = (await res.json().catch(() => ({}))) as Partial<TranslateResponse> & { error?: string };
  if (!res.ok) throw new Error(data.error || `/translate HTTP ${res.status}`);
  return { ...data, translations: data.translations ?? {} } as TranslateResponse;
}

/**
 * Fire-and-forget diagnostics line for the server log (speech engine and voice events). Lets
 * whoever runs the server see what a tab did without asking the user to open DevTools.
 */
export function clientLog(msg: string): void {
  if (typeof window === "undefined") return;
  try {
    void fetch(`${backendUrl()}/client-log`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ msg }),
      keepalive: true,
    }).catch(() => undefined);
  } catch {
    /* diagnostics never break the app */
  }
}

/** Short-lived Azure Speech token. 404 with {error} when Azure Speech is not configured on the server. */
export async function fetchSpeechToken(): Promise<SpeechToken> {
  const res = await fetch(`${backendUrl()}/speech/token`);
  if (!res.ok) {
    const j = (await res.json().catch(() => ({}))) as { error?: string };
    throw new Error(j.error || `token HTTP ${res.status}`);
  }
  return (await res.json()) as SpeechToken;
}
