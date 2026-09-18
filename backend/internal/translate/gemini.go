package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// Gemini translates with Google's Gemini API (a Google AI Studio key). It uses the same prompt
// and JSON contract as the Claude provider. The free tier allows only a handful of requests per
// minute; on HTTP 429 the chain moves on to the next provider.
type Gemini struct {
	key    string
	model  string
	system string
	http   *http.Client

	noThinking atomic.Bool // set once this model rejected thinkingConfig, so later calls skip it
}

// NewGemini creates the provider. model defaults to gemini-3.6-flash (set GEMINI_MODEL to change;
// GET /v1beta/models lists what a key can use).
func NewGemini(apiKey, model string) *Gemini {
	if model == "" {
		model = "gemini-3.6-flash"
	}
	return &Gemini{key: apiKey, model: model, system: systemPrompt(), http: &http.Client{Timeout: 40 * time.Second}}
}

// Name implements Provider.
func (g *Gemini) Name() string { return "gemini (" + g.model + ")" }

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent  `json:"system_instruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	GenerationConfig  map[string]any  `json:"generationConfig,omitempty"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

type geminiStatusError struct {
	code int
	msg  string
}

func (e *geminiStatusError) Error() string {
	suffix := ""
	if e.code == http.StatusTooManyRequests {
		suffix = " (free tier rate limit)"
	}
	return fmt.Sprintf("gemini HTTP %d%s: %s", e.code, suffix, e.msg)
}

// Translate implements Provider.
func (g *Gemini) Translate(ctx context.Context, text, declared string, targets []string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	want := wantList(targets, declared)
	user := userPrompt(text, declared, want)

	// Thinking off on flash models: this is a short translation, latency matters more.
	// Models that do not accept the setting answer 400 ("invalid argument", no detail); retry
	// once without it and remember, so the next calls do not pay the failed round trip again.
	thinking := !g.noThinking.Load()
	raw, err := g.generate(ctx, user, thinking)
	var se *geminiStatusError
	if errors.As(err, &se) {
		switch {
		case se.code == http.StatusBadRequest && thinking:
			if raw, err = g.generate(ctx, user, false); err == nil {
				g.noThinking.Store(true)
			}
		case se.code == http.StatusServiceUnavailable || se.code == http.StatusInternalServerError:
			// Free tier answers "high demand" 503 in short bursts; one quick retry usually lands.
			// (429 is a real rate limit: retrying immediately only makes it worse, let the chain move on.)
			select {
			case <-time.After(600 * time.Millisecond):
				raw, err = g.generate(ctx, user, thinking)
			case <-ctx.Done():
				return Result{}, ctx.Err()
			}
		}
	}
	if err != nil {
		return Result{}, err
	}
	return parseReply(raw, declared, want)
}

func (g *Gemini) generate(ctx context.Context, user string, thinkingOff bool) (string, error) {
	cfg := map[string]any{
		"temperature":      0.2,
		"maxOutputTokens":  2048,
		"responseMimeType": "application/json",
	}
	if thinkingOff && strings.Contains(g.model, "flash") {
		cfg["thinkingConfig"] = map[string]any{"thinkingBudget": 0}
	}
	body, err := json.Marshal(geminiRequest{
		SystemInstruction: &geminiContent{Parts: []geminiPart{{Text: g.system}}},
		Contents:          []geminiContent{{Role: "user", Parts: []geminiPart{{Text: user}}}},
		GenerationConfig:  cfg,
	})
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent", g.model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.key)
	res, err := g.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))

	var out geminiResponse
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode != http.StatusOK {
		msg := truncate(strings.TrimSpace(string(raw)), 200)
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return "", &geminiStatusError{code: res.StatusCode, msg: msg}
	}
	if out.PromptFeedback.BlockReason != "" {
		return "", fmt.Errorf("gemini blocked the prompt: %s", out.PromptFeedback.BlockReason)
	}
	if len(out.Candidates) == 0 {
		return "", errors.New("gemini returned no candidates")
	}
	var sb strings.Builder
	for _, p := range out.Candidates[0].Content.Parts {
		sb.WriteString(p.Text)
	}
	if sb.Len() == 0 {
		return "", fmt.Errorf("gemini returned empty text (finishReason %s)", out.Candidates[0].FinishReason)
	}
	return sb.String(), nil
}
