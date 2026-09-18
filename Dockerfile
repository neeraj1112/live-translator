# syntax=docker/dockerfile:1
# Single image: the Go server plus the built Next.js frontend it serves.
#   docker compose up --build            -> http://localhost:3040
#   docker compose --profile tunnel up   -> also a public Cloudflare URL (see `docker compose logs tunnel`)

# ---- frontend: Next.js static export -> /web/out ---------------------------------------------
FROM node:22-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# ---- backend: static Go binaries ------------------------------------------------------------
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/smoke  ./cmd/smoke \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tunnel ./cmd/tunnel

# ---- runtime --------------------------------------------------------------------------------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && mkdir -p /app/data
WORKDIR /app
COPY --from=build /out/ /app/
COPY --from=web /web/out /app/frontend/out
# cloudflared for the optional `tunnel` service (same image, different command).
COPY --from=cloudflare/cloudflared:latest /usr/local/bin/cloudflared /usr/local/bin/cloudflared
ENV PORT=3040 \
    STATIC_DIR=/app/frontend/out \
    TUNNEL_URL_FILE=/app/data/tunnel-url.txt
EXPOSE 3040
CMD ["/app/server"]
