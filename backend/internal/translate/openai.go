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
	"time"
)

// OpenAI translates with a GPT model through the Chat Completions API, using the same
// interpreter prompt and JSON reply contract as the Claude and Gemini providers.
type OpenAI struct {
	key    string
	model  string
	system string
	http   *http.Client
}

// NewOpenAI creates the provider. model defaults to gpt-4.1-mini (fast, cheap, good at
// register-aware translation); set OPENAI_MODEL to change.
func NewOpenAI(apiKey, model string) *OpenAI {
	if model == "" {
		model = "gpt-4.1-mini"
	}
	return &OpenAI{key: apiKey, model: model, system: systemPrompt(), http: &http.Client{Timeout: 40 * time.Second}}
}

// Name implements Provider.
func (o *OpenAI) Name() string { return "openai (" + o.model + ")" }

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
			Refusal string `json:"refusal"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error"`
}

type openAIStatusError struct {
	code int
	msg  string
}

func (e *openAIStatusError) Error() string {
	suffix := ""
	if e.code == http.StatusTooManyRequests {
		suffix = " (rate limit or no credit)"
	}
	return fmt.Sprintf("openai HTTP %d%s: %s", e.code, suffix, e.msg)
}

// reasoningModel reports whether the model takes reasoning-family parameters (no temperature,
// max_completion_tokens, reasoning_effort) instead of the classic ones.
func (o *OpenAI) reasoningModel() bool {
	m := strings.ToLower(o.model)
	return strings.HasPrefix(m, "gpt-5") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4")
}

// Translate implements Provider.
func (o *OpenAI) Translate(ctx context.Context, text, declared string, targets []string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	want := wantList(targets, declared)
	user := userPrompt(text, declared, want)

	raw, err := o.complete(ctx, user)
	var se *openAIStatusError
	if errors.As(err, &se) && (se.code == http.StatusServiceUnavailable || se.code == http.StatusInternalServerError || se.code == http.StatusBadGateway) {
		// Transient upstream hiccup: one quick retry. 429 is left to the chain (next provider).
		select {
		case <-time.After(600 * time.Millisecond):
			raw, err = o.complete(ctx, user)
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}
	if err != nil {
		return Result{}, err
	}
	return parseReply(raw, declared, want)
}

func (o *OpenAI) complete(ctx context.Context, user string) (string, error) {
	req := map[string]any{
		"model": o.model,
		"messages": []openAIMessage{
			{Role: "system", Content: o.system},
			{Role: "user", Content: user},
		},
		"response_format": map[string]string{"type": "json_object"},
	}
	if o.reasoningModel() {
		req["max_completion_tokens"] = 2048
		req["reasoning_effort"] = "minimal" // short translation: latency matters more than depth
	} else {
		req["max_tokens"] = 2048
		req["temperature"] = 0.2
	}
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+o.key)
	res, err := o.http.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))

	var out openAIResponse
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode != http.StatusOK {
		msg := truncate(strings.TrimSpace(string(raw)), 200)
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return "", &openAIStatusError{code: res.StatusCode, msg: msg}
	}
	if len(out.Choices) == 0 {
		return "", errors.New("openai returned no choices")
	}
	ch := out.Choices[0]
	if ch.Message.Refusal != "" {
		return "", fmt.Errorf("openai refused: %s", truncate(ch.Message.Refusal, 120))
	}
	if strings.TrimSpace(ch.Message.Content) == "" {
		return "", fmt.Errorf("openai returned empty text (finish_reason %s)", ch.FinishReason)
	}
	return ch.Message.Content, nil
}
