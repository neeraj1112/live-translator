package translate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"live-translator/backend/internal/lang"
)

// FreeGoogle is the unofficial endpoint used by many demos. Development fallback only: it
// rate-limits bursts and can change without notice.
type FreeGoogle struct {
	http *http.Client
}

// NewFreeGoogle creates the provider.
func NewFreeGoogle() *FreeGoogle {
	return &FreeGoogle{http: &http.Client{Timeout: 15 * time.Second}}
}

// Name implements Provider.
func (g *FreeGoogle) Name() string { return "free google gtx (dev only)" }

type gtxResult struct {
	text     string
	detected string
}

func (g *FreeGoogle) one(ctx context.Context, text, target string) (gtxResult, error) {
	q := url.Values{}
	q.Set("client", "gtx")
	q.Set("sl", "auto")
	q.Set("tl", lang.Must(target).Gtx)
	q.Set("dt", "t")
	q.Set("q", text)
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://translate.googleapis.com/translate_a/single?"+q.Encode(), nil)
		if err != nil {
			return gtxResult{}, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")
		res, err := g.http.Do(req)
		if err != nil {
			return gtxResult{}, err
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests && attempt < 2 {
			select {
			case <-time.After(time.Duration(400*(attempt+1)) * time.Millisecond):
				continue
			case <-ctx.Done():
				return gtxResult{}, ctx.Err()
			}
		}
		if res.StatusCode != http.StatusOK {
			suffix := ""
			if res.StatusCode == http.StatusTooManyRequests {
				suffix = " (rate limited, free endpoint)"
			}
			return gtxResult{}, fmt.Errorf("free translate HTTP %d%s", res.StatusCode, suffix)
		}
		var data []any
		if err := json.Unmarshal(raw, &data); err != nil || len(data) < 3 {
			return gtxResult{}, fmt.Errorf("free translate: unexpected response")
		}
		var sb strings.Builder
		if segs, ok := data[0].([]any); ok {
			for _, s := range segs {
				if seg, ok := s.([]any); ok && len(seg) > 0 {
					if t, ok := seg[0].(string); ok {
						sb.WriteString(t)
					}
				}
			}
		}
		detected, _ := data[2].(string)
		return gtxResult{text: strings.TrimSpace(sb.String()), detected: detected}, nil
	}
}

// Translate implements Provider: one request per target, in parallel, plus one more for the
// declared language when the detected language turned out to be different.
func (g *FreeGoogle) Translate(ctx context.Context, text, declared string, targets []string) (Result, error) {
	results := make([]gtxResult, len(targets))
	errs := make([]error, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t string) {
			defer wg.Done()
			results[i], errs[i] = g.one(ctx, text, t)
		}(i, t)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return Result{}, err
		}
	}
	if len(results) == 0 {
		return Result{}, fmt.Errorf("no targets")
	}
	detected := lang.Normalize(results[0].detected, declared)
	out := map[string]string{}
	for i, t := range targets {
		if t != detected {
			out[t] = results[i].text
		}
	}
	if detected != declared {
		r, err := g.one(ctx, text, declared)
		if err != nil {
			return Result{}, err
		}
		out[declared] = r.text
	}
	return Result{Detected: detected, Translations: out}, nil
}
