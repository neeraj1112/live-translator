// Live Translator server: REST + WebSocket rooms + pluggable translation + Azure Speech tokens.
// Speech recognition and synthesis run in the browser; only text reaches this server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"

	"live-translator/backend/internal/hub"
	"live-translator/backend/internal/lang"
	"live-translator/backend/internal/speech"
	"live-translator/backend/internal/translate"
)

type config struct {
	Port          int
	HTTPSPort     int
	CertDir       string
	StaticDir     string
	TunnelURLFile string

	ProviderOrder string // TRANSLATE_PROVIDERS, e.g. "azure,gemini,gtx"

	AnthropicKey string
	Model        string

	GeminiKey   string
	GeminiModel string

	OpenAIKey   string
	OpenAIModel string

	AzureTrKey      string
	AzureTrRegion   string
	AzureTrEndpoint string

	AzureSpeechKey    string
	AzureSpeechRegion string
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if n, err := strconv.Atoi(env(key, "")); err == nil && n > 0 {
		return n
	}
	return def
}

func loadConfig() config {
	_ = godotenv.Load() // optional .env in the working directory
	return config{
		Port:              envInt("PORT", 3040),
		HTTPSPort:         envInt("HTTPS_PORT", 3443),
		CertDir:           env("CERT_DIR", "certs"),
		StaticDir:         env("STATIC_DIR", filepath.Join("..", "frontend", "out")),
		TunnelURLFile:     env("TUNNEL_URL_FILE", "tunnel-url.txt"),
		ProviderOrder:     env("TRANSLATE_PROVIDERS", "claude,openai,gemini,azure,gtx"),
		AnthropicKey:      env("ANTHROPIC_API_KEY", ""),
		Model:             env("TRANSLATE_MODEL", "claude-opus-5"),
		GeminiKey:         env("GEMINI_API_KEY", ""),
		GeminiModel:       env("GEMINI_MODEL", "gemini-3.6-flash"),
		OpenAIKey:         env("OPENAI_API_KEY", ""),
		OpenAIModel:       env("OPENAI_MODEL", "gpt-4.1-mini"),
		AzureTrKey:        env("AZURE_TRANSLATOR_KEY", ""),
		AzureTrRegion:     env("AZURE_TRANSLATOR_REGION", ""),
		AzureTrEndpoint:   env("AZURE_TRANSLATOR_ENDPOINT", ""),
		AzureSpeechKey:    env("AZURE_SPEECH_KEY", ""),
		AzureSpeechRegion: env("AZURE_SPEECH_REGION", ""),
	}
}

func main() {
	log.SetFlags(log.Ltime)
	cfg := loadConfig()

	// Translation chain: the first provider wins, the next one is tried on error. Providers are
	// grouped by short name and TRANSLATE_PROVIDERS decides the order, because the best order
	// depends on the keys at hand (a paid LLM first; a 20-requests-a-day free tier last).
	groups := map[string][]translate.Provider{}
	if cfg.AnthropicKey != "" {
		groups["claude"] = append(groups["claude"], translate.NewClaude(cfg.AnthropicKey, cfg.Model))
	}
	if cfg.GeminiKey != "" {
		// Comma-separated list: free-tier quotas are per model, so a second model is a second bucket.
		for _, m := range strings.Split(cfg.GeminiModel, ",") {
			if m = strings.TrimSpace(m); m != "" {
				groups["gemini"] = append(groups["gemini"], translate.NewGemini(cfg.GeminiKey, m))
			}
		}
	}
	if cfg.OpenAIKey != "" {
		groups["openai"] = append(groups["openai"], translate.NewOpenAI(cfg.OpenAIKey, cfg.OpenAIModel))
	}
	if cfg.AzureTrKey != "" {
		groups["azure"] = append(groups["azure"], translate.NewAzureTranslator(cfg.AzureTrKey, cfg.AzureTrRegion, cfg.AzureTrEndpoint))
	}
	groups["gtx"] = []translate.Provider{translate.NewFreeGoogle()}

	defaultOrder := []string{"claude", "openai", "gemini", "azure", "gtx"}
	known := map[string]bool{}
	for _, n := range defaultOrder {
		known[n] = true
	}
	var providers []translate.Provider
	for _, name := range strings.Split(cfg.ProviderOrder, ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		if !known[name] {
			log.Printf("TRANSLATE_PROVIDERS: unknown provider %q (use claude, openai, gemini, azure, gtx), skipped", name)
			continue
		}
		providers = append(providers, groups[name]...) // nil when that key is not configured
		delete(groups, name)
	}
	for _, name := range defaultOrder { // configured but not listed: after the listed ones
		providers = append(providers, groups[name]...)
	}
	chain := translate.NewChain(providers...)

	tokens := speech.New(cfg.AzureSpeechKey, cfg.AzureSpeechRegion)

	// Optional TLS listener: browsers allow the microphone only on https:// or localhost.
	certFile := filepath.Join(cfg.CertDir, "cert.pem")
	keyFile := filepath.Join(cfg.CertDir, "key.pem")
	tlsEnabled := fileExists(certFile) && fileExists(keyFile)
	var httpsPort *int
	if tlsEnabled {
		p := cfg.HTTPSPort
		httpsPort = &p
	}

	inviteBases := func() []hub.InviteBase {
		list := []hub.InviteBase{}
		if url, age, ok := readTunnelURL(cfg.TunnelURLFile); ok {
			list = append(list, hub.InviteBase{Kind: "public", URL: url, AgeMin: age})
		}
		if tlsEnabled {
			for _, ip := range lanAddresses() {
				list = append(list, hub.InviteBase{Kind: "lan", URL: fmt.Sprintf("https://%s:%d", ip, cfg.HTTPSPort)})
			}
		}
		return list
	}

	rooms := hub.New(hub.Options{Translator: chain, HTTPSPort: httpsPort, InviteBases: inviteBases})

	speechInfo := func() map[string]any {
		if tokens.Configured() {
			return map[string]any{"engine": "azure", "region": cfg.AzureSpeechRegion}
		}
		return map[string]any{"engine": "browser"}
	}

	mux := http.NewServeMux()
	mux.Handle("/ws", rooms)

	mux.HandleFunc("GET /langs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"languages":   lang.Table{},
			"translation": chain.Description(),
			"speech":      speechInfo(),
		})
	})

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		var model any
		if cfg.AnthropicKey != "" {
			model = cfg.Model
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"provider":    chain.Description(),
			"model":       model,
			"langs":       lang.Codes,
			"translation": chain.Description(),
			"speech":      speechInfo(),
			"https":       tlsEnabled,
			"httpsPort":   httpsPort,
			"connections": rooms.Count(),
		})
	})

	mux.HandleFunc("GET /speech/token", func(w http.ResponseWriter, r *http.Request) {
		if !tokens.Configured() {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Azure Speech not configured (AZURE_SPEECH_KEY / AZURE_SPEECH_REGION)"})
			return
		}
		t, err := tokens.Get(r.Context())
		if err != nil {
			log.Printf("[speech token] %v", err)
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		// One line per browser fetch (tokens are cached 9 min): shows which tabs run the Azure engine.
		log.Printf("[speech token] issued to %s (%s)", r.RemoteAddr, truncateUA(r.UserAgent()))
		writeJSON(w, http.StatusOK, t)
	})

	// Browser diagnostics: the page reports speech-engine and voice events here so that what
	// happens inside a tab (which engine loaded, why a translation was or was not spoken, TTS
	// errors) shows up next to the server log instead of only in that user's DevTools.
	mux.HandleFunc("POST /client-log", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Msg string `json:"msg"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Msg) == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		msg := strings.ReplaceAll(strings.TrimSpace(body.Msg), "\n", " ")
		if len(msg) > 600 {
			msg = msg[:600]
		}
		log.Printf("[client %s] %s", r.RemoteAddr, msg)
		w.WriteHeader(http.StatusNoContent)
	})

	// CLI check:
	//   curl -X POST localhost:3040/translate -H "Content-Type: application/json" -d "{\"text\":\"...\",\"source\":\"hi\",\"targets\":[\"ko\"]}"
	mux.HandleFunc("POST /translate", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text    string   `json:"text"`
			Source  string   `json:"source"`
			Target  string   `json:"target"`
			Targets []string `json:"targets"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 100<<10)
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
			return
		}
		text := strings.TrimSpace(body.Text)
		if text == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "text required"})
			return
		}
		declared := lang.Normalize(body.Source, "hi")
		targets := body.Targets
		if len(targets) == 0 {
			t := body.Target
			if t == "" {
				t = lang.DefaultPartner(declared)
			}
			targets = []string{t}
		}
		started := time.Now()
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		res, err := chain.Translate(ctx, text, declared, targets)
		if err != nil {
			log.Printf("[translate] %v", err)
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"provider": res.Provider, "original": text, "detected": res.Detected,
			"translations": res.Translations, "ms": time.Since(started).Milliseconds(),
		})
	})

	// Built frontend (Next.js static export). Without it the API still works and / explains how to build.
	staticDir, staticOK := resolveStatic(cfg.StaticDir)
	if staticOK {
		mux.Handle("/", spaHandler(staticDir))
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"service": "live-translator backend",
				"hint":    "frontend not built: run `npm run build` in ../frontend (or `npm run dev` for development)",
				"api":     []string{"GET /langs", "GET /health", "GET /speech/token", "POST /translate", "WS /ws"},
			})
		})
	}

	handler := cors(mux)

	if tlsEnabled {
		go func() {
			addr := fmt.Sprintf(":%d", cfg.HTTPSPort)
			srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
			if err := srv.ListenAndServeTLS(certFile, keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("https listener stopped: %v", err)
			}
		}()
	}

	log.Printf("Live Translator  http://localhost:%d", cfg.Port)
	log.Printf("  translation : %s", chain.Description())
	if tokens.Configured() {
		log.Printf("  speech      : Azure Speech (%s)", cfg.AzureSpeechRegion)
	} else {
		log.Printf("  speech      : browser Web Speech API (set AZURE_SPEECH_KEY/REGION for Azure)")
	}
	log.Printf("  languages   : %d", len(lang.Codes))
	if staticOK {
		log.Printf("  frontend    : %s", staticDir)
	} else {
		log.Printf("  frontend    : not built (%s missing); API only", cfg.StaticDir)
	}
	if tlsEnabled {
		for _, ip := range lanAddresses() {
			log.Printf("  other devices (mic needs https): https://%s:%d/", ip, cfg.HTTPSPort)
		}
		log.Printf("  first visit shows a certificate warning (self-signed): Advanced -> Proceed.")
	} else {
		log.Printf("  no %s/ certs found: mic works on localhost only (see README).", cfg.CertDir)
	}

	srv := &http.Server{Addr: fmt.Sprintf(":%d", cfg.Port), Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// ---- helpers ------------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// cors lets the Next.js dev server (another port) call the API. Tighten for production.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// truncateUA keeps the browser family out of a long user-agent string for logs.
func truncateUA(ua string) string {
	for _, k := range []string{"Edg/", "Chrome/", "Firefox/", "Safari/"} {
		if i := strings.Index(ua, k); i >= 0 {
			end := i + len(k)
			for end < len(ua) && ua[end] != ' ' {
				end++
			}
			return ua[i:end]
		}
	}
	if len(ua) > 40 {
		return ua[:40]
	}
	return ua
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func resolveStatic(dir string) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	if !fileExists(filepath.Join(abs, "index.html")) {
		return "", false
	}
	return abs, true
}

// spaHandler serves the static export; unknown extension-less paths fall back to index.html.
func spaHandler(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		if filepath.Ext(r.URL.Path) == "" {
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		http.NotFound(w, r)
	})
}

// readTunnelURL returns the public URL written by cmd/tunnel and its age in minutes.
func readTunnelURL(file string) (string, int, bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", 0, false
	}
	url := strings.TrimSpace(string(b))
	if !strings.HasPrefix(url, "https://") {
		return "", 0, false
	}
	age := 0
	if st, err := os.Stat(file); err == nil {
		age = int(time.Since(st.ModTime()).Minutes())
	}
	return url, age, true
}

func lanAddresses() []string {
	out := []string{}
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, it := range ifaces {
		if it.Flags&net.FlagUp == 0 || it.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := it.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
				out = append(out, ipn.IP.String())
			}
		}
	}
	return out
}
