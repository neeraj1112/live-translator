# Live Translator — frontend

Next.js (App Router, TypeScript, static export) client for the Live Translator Go backend. One page: a start screen, then the call screen with live cards, voice output, invite links and settings. Speech recognition and synthesis run in the browser (Web Speech API or Azure Speech via short-lived tokens); the backend translates and relays over a WebSocket.

## Development

```bash
npm install
copy .env.example .env.local        # NEXT_PUBLIC_BACKEND_URL=http://localhost:3040
npm run dev                         # http://localhost:3000
```

`NEXT_PUBLIC_BACKEND_URL` points the page at the Go server for `GET /langs`, `GET /speech/token`, `POST /translate` and the `/ws` WebSocket. Leave it unset when the backend serves the built frontend from the same origin.

## Build

```bash
npm run typecheck
npm run build                       # writes ./out (static export)
```

The Go backend serves `out/` as its web root, so in production the page and the API share one origin and no environment variable is needed.

## URL parameters

Every start-screen setting can come from the URL. Keys are case- and separator-insensitive; language values accept a code (`ko`), a locale (`ko-KR`) or a name (`Korean`). Anything unrecognised is listed on the start screen instead of being ignored.

| Setting | Parameter (any of) |
|---|---|
| Room | `room`, `r` |
| Your name | `name`, `n`, `who`, `me` |
| Your language | `lang`, `language`, `my`, `mine`, `from`, `speak`, `ispeak`, `source` |
| Other side's language | `partner`, `client`, `other`, `otherside`, `othersidespeaks`, `to`, `they`, `them`, `guest`, `target` |
| Skip the start screen | `autojoin=1` (`auto=1`) |
| Treat the page load as the sound-enabling click (kiosks, automated checks) | `sound=1` together with `autojoin=1` |
| Force a speech engine | `engine=browser` / `engine=azure` |
| Design preview, no session | `preview=1` (add `debug=1` for layout diagnostics in the log line) |

Example, two tabs on one laptop:

```
http://localhost:3000/?name=Neeraj&lang=hi&autojoin=1
http://localhost:3000/?name=Client&lang=ko&autojoin=1
```

Tabs on the same machine coordinate through a `BroadcastChannel` so a tab pauses its microphone while another tab is speaking. Keep the mic on in one tab at a time.

## Layout

- `app/` — layout (metadata, theme, favicon), page (Suspense shell), `globals.css`
- `components/` — TopBar, SetupCard, CallScreen, ParticipantChips, InvitePanel, SettingsPanel, MessageCard, Dock
- `hooks/useSession.ts` — binds the session controller to React with `useSyncExternalStore`
- `lib/session.ts` — the session controller: WebSocket transport with reconnect, recognition state machine, TTS queue, cross-tab coordination, feed
- `lib/speech/` — the `SpeechEngine` interface and the browser and Azure engines (the Azure SDK is loaded on demand)
- `lib/backend.ts`, `lib/params.ts`, `lib/types.ts` — API calls, URL parameter handling, shared types
