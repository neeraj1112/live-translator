package translate

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"live-translator/backend/internal/lang"
)

// Claude translates with one model call for every target language. The prompt enforces the
// polite business register (Korean 합쇼체/해요체, Japanese です/ます, Hindi आप) and keeps
// numbers, dates and brand names intact.
type Claude struct {
	client anthropic.Client
	model  string
	system string
}

// NewClaude creates the provider. model defaults to claude-opus-5.
func NewClaude(apiKey, model string) *Claude {
	if model == "" {
		model = "claude-opus-5"
	}
	return &Claude{
		client: anthropic.NewClient(option.WithAPIKey(apiKey)),
		model:  model,
		system: systemPrompt(),
	}
}

func systemPrompt() string {
	return strings.Join([]string{
		"You are a real-time interpreter on a business call. You receive one fragment of a speech-recognition transcript at a time.",
		"",
		"Task: detect the language of the fragment, then translate it into each requested target language except the detected one.",
		"Supported language codes: " + lang.Description() + ".",
		"",
		"Return ONLY a JSON object, no prose, no code fence:",
		`{"detected":"<code>","translations":{"<code>":"<text>", ...}}`,
		"",
		"Rules:",
		"- Hindi input may be Hinglish (Hindi-English mix) in Devanagari or Latin script. Classify it as hi.",
		"- Every output uses the polite business register of its language. Korean: 합쇼체 or 해요체, never 반말. Japanese: です/ます. Hindi/Urdu: आप / آپ forms.",
		"- Hindi output: natural spoken Hindi as an Indian software team would say it; keep common English technical words as-is.",
		"- Keep every number, date, time, currency amount, percentage and version number exactly as spoken.",
		"- Keep brand names, product names and acronyms as-is: Talking Club, Toss, Firebase, Naver, Kakao, API, QA, iOS, Android, OTP, PG.",
		"- The transcript may contain speech-recognition errors. Translate the most likely intended meaning.",
		"- If the fragment is empty, only noise, or a lone filler word, return empty strings.",
	}, "\n")
}

// Name implements Provider.
func (c *Claude) Name() string { return "claude (" + c.model + ")" }

var fallbackBetaErr = regexp.MustCompile(`(?i)fallback|beta`)

// Translate implements Provider.
func (c *Claude) Translate(ctx context.Context, text, declared string, targets []string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	want := wantList(targets, declared)
	raw, err := c.callWithFallback(ctx, userPrompt(text, declared, want))
	if err != nil {
		return Result{}, err
	}
	return parseReply(raw, declared, want)
}

// callWithFallback asks the API to re-run a refused request on a fallback model (server-side
// fallback beta). Organisations without the beta get one plain retry instead of a failure.
func (c *Claude) callWithFallback(ctx context.Context, user string) (string, error) {
	resp, err := c.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:        anthropic.Model(c.model),
		MaxTokens:    2048,
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow}, // latency matters more than depth here
		System:       []anthropic.BetaTextBlockParam{{Text: c.system}},
		Messages:     []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(user))},
		Betas:        []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks:    anthropic.BetaFallbacksParamOfDefault(),
	})
	if err == nil {
		if resp.StopReason == anthropic.BetaStopReasonRefusal {
			return "", errors.New("translation refused by model")
		}
		var sb strings.Builder
		for _, b := range resp.Content {
			if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
				sb.WriteString(t.Text)
			}
		}
		return sb.String(), nil
	}

	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 400 || !fallbackBetaErr.MatchString(apiErr.Error()) {
		return "", err
	}

	plain, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:        anthropic.Model(c.model),
		MaxTokens:    2048,
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
		System:       []anthropic.TextBlockParam{{Text: c.system}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(user))},
	})
	if err != nil {
		return "", err
	}
	if plain.StopReason == anthropic.StopReasonRefusal {
		return "", errors.New("translation refused by model")
	}
	var sb strings.Builder
	for _, b := range plain.Content {
		if t, ok := b.AsAny().(anthropic.TextBlock); ok {
			sb.WriteString(t.Text)
		}
	}
	return sb.String(), nil
}
