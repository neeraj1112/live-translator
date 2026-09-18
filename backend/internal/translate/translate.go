// Package translate runs a provider chain: the first configured provider wins, the next one is
// tried on error. Every provider detects the source language itself and returns translations
// for each requested target except the detected one.
package translate

import (
	"context"
	"errors"
	"log"
	"sort"
	"strings"
	"sync"

	"live-translator/backend/internal/lang"
)

// Result is one detect-and-translate outcome.
type Result struct {
	Detected     string            `json:"detected"`
	Translations map[string]string `json:"translations"`
	Provider     string            `json:"provider"`
}

// Provider is one translation backend.
type Provider interface {
	Name() string
	Translate(ctx context.Context, text, declared string, targets []string) (Result, error)
}

// Chain tries providers in order and remembers recent results: the client sends a live
// (interim) text and then the same text again as final.
type Chain struct {
	providers []Provider

	mu    sync.Mutex
	cache map[string]Result
	order []string
}

const cacheSize = 200

// NewChain builds a chain from the given providers (at least one).
func NewChain(providers ...Provider) *Chain {
	return &Chain{providers: providers, cache: map[string]Result{}}
}

// Description is "a -> b -> c" for logs and the UI.
func (c *Chain) Description() string {
	names := make([]string, 0, len(c.providers))
	for _, p := range c.providers {
		names = append(names, p.Name())
	}
	return strings.Join(names, " -> ")
}

// Translate detects the language of text and translates it into the given targets.
func (c *Chain) Translate(ctx context.Context, text, declared string, targets []string) (Result, error) {
	list := uniqueTargets(targets, declared)
	if len(list) == 0 {
		if declared == "en" {
			list = []string{"hi"}
		} else {
			list = []string{"en"}
		}
	}
	sorted := append([]string(nil), list...)
	sort.Strings(sorted)
	key := declared + "|" + strings.Join(sorted, ",") + "|" + text

	c.mu.Lock()
	if r, ok := c.cache[key]; ok {
		c.mu.Unlock()
		return r, nil
	}
	c.mu.Unlock()

	var lastErr error
	for _, p := range c.providers {
		r, err := p.Translate(ctx, text, declared, list)
		if err != nil {
			lastErr = err
			log.Printf("[translate] %s failed, trying next: %v", p.Name(), err)
			continue
		}
		if r.Translations == nil {
			r.Translations = map[string]string{}
		}
		r.Provider = p.Name()
		c.remember(key, r)
		return r, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no translation provider")
	}
	return Result{}, lastErr
}

func (c *Chain) remember(key string, r Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.cache[key]; !ok {
		c.order = append(c.order, key)
	}
	c.cache[key] = r
	for len(c.order) > cacheSize {
		delete(c.cache, c.order[0])
		c.order = c.order[1:]
	}
}

func uniqueTargets(targets []string, declared string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range targets {
		code := lang.Normalize(t, "")
		if code == "" || code == declared || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	return out
}

// wantList is targets plus the declared language, de-duplicated, in order.
func wantList(targets []string, declared string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range append(append([]string{}, targets...), declared) {
		if seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}
