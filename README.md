# Live Translator

Real-time speech interpretation for business calls. Each participant opens one browser page next to the meeting (Google Meet, Teams, Zoom), speaks their own language, and reads and hears everyone else in theirs. Built for Hindi/Hinglish and English on one side and Korean on the other; 26 languages supported.

```
 Hindi speaker (browser)                                     Korean listener (browser)
 ┌──────────────────────────┐                                ┌──────────────────────────┐
 │ mic → speech-to-text     │ ── text over WebSocket ──►     │ Korean text on screen    │
 │ (Web Speech / Azure)     │        Go server               │ Korean neural voice      │
 │ Hindi text + voice ◄──── │  ◄── translated text ──        │ mic → speech-to-text     │
 └──────────────────────────┘   detects language,            └──────────────────────────┘
                                translates to every
                                other language in the room
                                (Claude → Azure → fallback)
```

- **Speech stays in the browser.** Recognition and synthesis run client-side (Web Speech API in Chrome/Edge, or the Azure Speech SDK in any browser). Only text reaches the server.
- **The server detects the language itself** and translates into the languages of the other people in the room, so a wrongly configured tab still works.
- **Live captions.** The interim transcript is translated once it is stable for 0.8 s, then refined by the final sentence under the same card. Voice plays only on final text.
- **Translation quality where it matters.** Claude is prompted for the polite business register (Korean 합쇼체/해요체, Japanese です/ます, Hindi आप), keeps numbers, dates, amounts and product names intact, and handles Hinglish code-switching. Numbers are highlighted in every card because that is where interpretation mistakes cost money.
- **Provider chain.** Claude → OpenAI → Gemini → Azure AI Translator → free fallback, order configurable. The first configured provider wins; the next one is tried on error. The LLM providers share one interpreter prompt, so any of them gives register-aware output; Azure gets script and Hinglish hints so its auto-detection does not misfire.
- **Nothing to install for the other side.** One invite link puts them in the room with their language preselected.

## Stack

| Layer | Technology |
|---|---|
| Backend | Go 1.26, `net/http`, `gorilla/websocket`, Anthropic Go SDK |
| Frontend | Next.js 15 (App Router, static export), React 19, TypeScript |
| Speech | Web Speech API (browser) or Azure Speech SDK (optional) |
| Translation | Claude (`claude-opus-5`), OpenAI (`gpt-4.1-mini`), Gemini (`gemini-3.6-flash`), Azure AI Translator, free fallback |
| Packaging | Docker multi-stage image (frontend + backend), Docker Compose |

## Run

### Docker (recommended)

```bash
cp backend/.env.example backend/.env      # add ANTHROPIC_API_KEY (or Azure keys); everything is optional
docker compose up --build                 # http://localhost:3040
```

Public link for someone outside your network (Cloudflare quick tunnel, no account needed):

```bash
docker compose --profile tunnel up --build
docker compose logs -f tunnel             # prints PUBLIC URL + ready-made invite links
```

The Invite panel inside the app shows the same public link automatically.

### Local development

Backend (port 3040):

```bash
cd backend
cp .env.example .env
go run ./cmd/server
```

Frontend with hot reload (port 3000, talks to the backend on 3040):

```bash
cd frontend
npm install
cp .env.example .env.local               # NEXT_PUBLIC_BACKEND_URL=http://localhost:3040
npm run dev
```

`npm run build` writes the static export to `frontend/out`; the Go server serves it at `/` when present, so one port is enough in production.

## Configuration (`backend/.env`)

| Variable | Purpose |
|---|---|
| `TRANSLATE_PROVIDERS` | Chain order, comma-separated from `claude`, `openai`, `gemini`, `azure`, `gtx`. Default `claude,openai,gemini,azure,gtx`. Unconfigured names are skipped. With free keys only, `azure,gemini,gtx` is the sensible order (Azure F0: 2M chars/month; Gemini free tier: 20 requests/day per model). |
| `ANTHROPIC_API_KEY` | Enables Claude translation (best quality, register control). |
| `OPENAI_API_KEY`, `OPENAI_MODEL` | Enables OpenAI GPT models with the same interpreter prompt. Default `gpt-4.1-mini`; `gpt-5-mini` works too (reasoning parameters are set automatically). |
| `TRANSLATE_MODEL` | Claude model, default `claude-opus-5`. |
| `GEMINI_API_KEY`, `GEMINI_MODEL` | Enables Gemini (Google AI Studio key; free tier available). Default `gemini-3.6-flash`; a comma-separated list tries each model in order, which matters on the free tier because quotas are per model. |
| `AZURE_TRANSLATOR_KEY`, `AZURE_TRANSLATOR_REGION` | Enables Azure AI Translator as the next provider. |
| `AZURE_SPEECH_KEY`, `AZURE_SPEECH_REGION` | Switches the browser to the Azure Speech SDK: any browser, neural voices for all languages. The key stays on the server; the page gets 10-minute tokens. |
| `PORT` | HTTP port, default `3040`. |
| `HTTPS_PORT`, `CERT_DIR` | Optional TLS listener (`certs/cert.pem`, `certs/key.pem`) so other devices on the LAN can use the microphone. |
| `STATIC_DIR` | Built frontend to serve, default `../frontend/out`. |
| `TUNNEL_URL_FILE` | Where the tunnel helper writes the public URL, default `tunnel-url.txt`. |

## API

| Method | Path | Description |
|---|---|---|
| `GET` | `/langs` | Language table, active translation chain, speech engine. |
| `GET` | `/health` | Status, providers, connection count. |
| `GET` | `/speech/token` | Short-lived Azure Speech token (404 when not configured). |
| `POST` | `/translate` | `{ "text", "source", "targets": [] }` → detected language + translations. |
| `POST` | `/client-log` | `{ "msg" }` → one line in the server log. The page reports speech-engine and voice events here, so a tab's behaviour is visible without DevTools. |
| `WS` | `/ws` | Realtime rooms (below). |

WebSocket frames are JSON:

```
client → server   {"type":"join","room","name","lang","partner"}
                  {"type":"utterance","key","text","isFinal","clientTs"}
server → client   {"type":"welcome","id"}
                  {"type":"presence","room","participants":[...],"provider","inviteBases":[...]}
                  {"type":"pending", id, from, original, targets}          translation started
                  {"type":"message", id, sourceLang, translations, ms, …}   translation done
```

The same `id` is used for the live (interim) text and the final text of one utterance, so the card updates in place.

```bash
curl -X POST localhost:3040/translate -H "Content-Type: application/json" \
     -d '{"text":"refund API 500 error de raha hai","source":"hi","targets":["ko"]}'
```

## Layout

```
backend/
  cmd/server      HTTP + WebSocket server (serves the built frontend)
  cmd/tunnel      Cloudflare quick-tunnel helper, writes the public URL for the Invite panel
  cmd/smoke       WebSocket protocol smoke test (3 clients, 3 languages)
  internal/lang   language table (recognizer tags, voices, provider codes)
  internal/translate  provider chain: Claude, OpenAI, Gemini, Azure Translator, free fallback, result cache
  internal/hub    rooms, presence, utterance fan-out
  internal/speech Azure Speech token cache
frontend/
  app/            Next.js App Router (layout, page, global styles)
  components/     setup card, call screen, message cards, invite and settings panels
  lib/            WebSocket session controller, speech engines (browser, Azure), URL params
Dockerfile, docker-compose.yml
```

## Testing

```bash
# protocol smoke test against a running server
cd backend && go run ./cmd/smoke                 # URL=ws://host:port/ws to override
# inside Docker
docker compose exec app /app/smoke
```

Expected: the Korean client receives a live and a final frame with the same id and a Korean translation; the Japanese client receives Japanese for the same utterance; Korean input reaches the Hindi client as Hindi.

## Notes

- Browsers allow the microphone only on `https://` or `localhost`. For another laptop on the same network, either use the tunnel or drop a self-signed certificate into `backend/certs/`.
- Chrome and Edge have built-in speech recognition. Firefox and Safari need the Azure Speech engine.
- Browsers block audio output until the page has been clicked once; the app shows an "Enable sound" button for that.
- Change either language after joining; recognition restarts on the new locale and the room is informed.
