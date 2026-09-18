package translate

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"live-translator/backend/internal/lang"
)

// Shared pieces for the LLM-based providers (Claude, Gemini): the same user prompt and the
// same JSON reply contract, so switching provider does not change behaviour on Hinglish
// input or the polite Korean register.

type llmReply struct {
	Detected     string            `json:"detected"`
	Translations map[string]string `json:"translations"`
}

// userPrompt tells the model what the speaker configured and which languages are wanted.
func userPrompt(text, declared string, want []string) string {
	names := make([]string, 0, len(want))
	for _, w := range want {
		names = append(names, fmt.Sprintf("%s (%s)", w, lang.Must(w).Name))
	}
	return fmt.Sprintf("Speaker's configured language (may be wrong): %s (%s)\nTarget languages: %s\n\nTranscript:\n%s",
		declared, lang.Must(declared).Name, strings.Join(names, ", "), text)
}

// parseReply extracts {"detected","translations"} from the model output, tolerating prose or
// code fences around the JSON, and drops the translation for the detected language itself.
func parseReply(raw, declared string, want []string) (Result, error) {
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end < start {
		return Result{}, errors.New("model did not return JSON")
	}
	var reply llmReply
	if err := json.Unmarshal([]byte(raw[start:end+1]), &reply); err != nil {
		return Result{}, fmt.Errorf("model JSON invalid: %w", err)
	}
	detected := lang.Normalize(reply.Detected, declared)
	out := map[string]string{}
	for _, l := range want {
		if l == detected {
			continue
		}
		if t, ok := reply.Translations[l]; ok {
			out[l] = strings.TrimSpace(t)
		}
	}
	return Result{Detected: detected, Translations: out}, nil
}
