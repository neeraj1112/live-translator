package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"live-translator/backend/internal/lang"
)

// AzureTranslator calls Azure AI Translator: one request, auto-detect, all targets at once.
type AzureTranslator struct {
	key      string
	region   string
	endpoint string
	http     *http.Client
}

// NewAzureTranslator creates the provider. endpoint defaults to the global one.
func NewAzureTranslator(key, region, endpoint string) *AzureTranslator {
	if endpoint == "" {
		endpoint = "https://api.cognitive.microsofttranslator.com"
	}
	return &AzureTranslator{key: key, region: region, endpoint: strings.TrimRight(endpoint, "/"), http: &http.Client{Timeout: 20 * time.Second}}
}

// Name implements Provider.
func (a *AzureTranslator) Name() string {
	if a.region != "" {
		return "azure translator (" + a.region + ")"
	}
	return "azure translator"
}

type azureItem struct {
	DetectedLanguage struct {
		Language string `json:"language"`
	} `json:"detectedLanguage"`
	Translations []struct {
		Text string `json:"text"`
		To   string `json:"to"`
	} `json:"translations"`
}

// sourceHint decides whether to tell Azure the source language instead of letting it guess:
// romanized Hindi ("hi-Latn", which Azure transliterates before translating) or the language
// the script makes obvious. "" keeps auto-detection (plain Latin text could be any language).
func sourceHint(text, declared string) string {
	if declared == "hi" && looksRomanizedHindi(text) {
		return "hi-Latn"
	}
	if code := scriptHint(text, declared); code != "" {
		if tr := lang.Must(code).AzureTr; tr != "" {
			return tr
		}
		return code
	}
	return ""
}

// Translate implements Provider.
func (a *AzureTranslator) Translate(ctx context.Context, text, declared string, targets []string) (Result, error) {
	from := sourceHint(text, declared)
	res, detectedRaw, err := a.call(ctx, text, declared, targets, from)
	if err != nil {
		return Result{}, err
	}
	// Auto-detect named a language we do not support (and then usually returned the text
	// untranslated): trust the speaker's setting instead and translate once more.
	if from == "" && detectedRaw != "" && lang.Normalize(detectedRaw, "") == "" {
		src := declared
		if tr := lang.Must(declared).AzureTr; tr != "" {
			src = tr
		}
		if res2, _, err2 := a.call(ctx, text, declared, targets, src); err2 == nil {
			return res2, nil
		}
	}
	return res, nil
}

// call performs one /translate request. from="" means auto-detect. detectedRaw is Azure's own
// language guess ("" when from was given).
func (a *AzureTranslator) call(ctx context.Context, text, declared string, targets []string, from string) (Result, string, error) {
	q := url.Values{}
	q.Set("api-version", "3.0")
	if from != "" {
		q.Set("from", from)
	}
	for _, l := range wantList(targets, declared) {
		code := l
		if tr := lang.Must(l).AzureTr; tr != "" {
			code = tr
		}
		q.Add("to", code)
	}
	body, _ := json.Marshal([]map[string]string{{"Text": text}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint+"/translate?"+q.Encode(), bytes.NewReader(body))
	if err != nil {
		return Result{}, "", err
	}
	req.Header.Set("Ocp-Apim-Subscription-Key", a.key)
	req.Header.Set("Content-Type", "application/json")
	if a.region != "" {
		req.Header.Set("Ocp-Apim-Subscription-Region", a.region)
	}
	res, err := a.http.Do(req)
	if err != nil {
		return Result{}, "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return Result{}, "", fmt.Errorf("azure translator HTTP %d: %s", res.StatusCode, truncate(string(raw), 200))
	}
	var items []azureItem
	if err := json.Unmarshal(raw, &items); err != nil || len(items) == 0 {
		return Result{}, "", fmt.Errorf("azure translator: unexpected response")
	}
	item := items[0]
	// With an explicit source Azure returns no detectedLanguage: the source is what we said.
	detected := declared
	if from != "" {
		detected = lang.Normalize(from, declared) // "hi-Latn" -> hi, "zh-Hans" -> zh
	} else {
		detected = lang.Normalize(item.DetectedLanguage.Language, declared)
	}
	out := map[string]string{}
	for _, t := range item.Translations {
		code := lang.Normalize(t.To, "")
		if code != "" && code != detected {
			out[code] = strings.TrimSpace(t.Text)
		}
	}
	return Result{Detected: detected, Translations: out}, item.DetectedLanguage.Language, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
