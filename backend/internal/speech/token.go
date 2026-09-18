// Package speech issues short-lived Azure Speech tokens so the browser SDK never sees the key.
package speech

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// TokenSource caches a 10-minute Azure Speech token for 9 minutes.
type TokenSource struct {
	Key    string
	Region string

	mu    sync.Mutex
	token string
	exp   time.Time
	http  *http.Client
}

// Token is what the browser receives.
type Token struct {
	Token     string `json:"token"`
	Region    string `json:"region"`
	ExpiresAt int64  `json:"expiresAt"` // unix ms
}

// New creates a token source. Configured reports whether both settings are present.
func New(key, region string) *TokenSource {
	return &TokenSource{Key: key, Region: region, http: &http.Client{Timeout: 15 * time.Second}}
}

// Configured is true when key and region are both set.
func (s *TokenSource) Configured() bool { return s != nil && s.Key != "" && s.Region != "" }

// Get returns a cached token or fetches a new one.
func (s *TokenSource) Get(ctx context.Context) (Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Now().Before(s.exp.Add(-time.Minute)) {
		return Token{Token: s.token, Region: s.Region, ExpiresAt: s.exp.UnixMilli()}, nil
	}
	url := fmt.Sprintf("https://%s.api.cognitive.microsoft.com/sts/v1.0/issueToken", s.Region)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Ocp-Apim-Subscription-Key", s.Key)
	res, err := s.http.Do(req)
	if err != nil {
		return Token{}, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK {
		msg := string(body)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return Token{}, fmt.Errorf("azure speech token HTTP %d: %s", res.StatusCode, msg)
	}
	s.token = string(body)
	s.exp = time.Now().Add(9 * time.Minute)
	return Token{Token: s.token, Region: s.Region, ExpiresAt: s.exp.UnixMilli()}, nil
}
