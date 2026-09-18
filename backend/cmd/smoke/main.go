// WebSocket protocol smoke test: three clients (Hindi, Korean, Japanese) in one room.
// The Hindi client sends a live (interim) text and then the final text under the same key.
// Expect: the Korean client gets pending + message frames with the SAME id, the final message
// carries Korean, the Japanese client gets Japanese, and Korean input reaches the Hindi client
// as Hindi.  Run:  go run ./cmd/smoke   (server must be up; URL=ws://host:port/ws to override)
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type frame struct {
	Type         string            `json:"type"`
	ID           string            `json:"id"`
	FromID       string            `json:"fromId"`
	From         string            `json:"from"`
	Original     string            `json:"original"`
	SourceLang   string            `json:"sourceLang"`
	Translations map[string]string `json:"translations"`
	Error        *string           `json:"error"`
	IsFinal      bool              `json:"isFinal"`
	Participants []struct {
		Name string `json:"name"`
		Lang string `json:"lang"`
	} `json:"participants"`
}

type peer struct {
	name string
	conn *websocket.Conn
	id   string

	mu     sync.Mutex
	frames []frame
}

func dial(url, name, lang string) (*peer, error) {
	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		return nil, err
	}
	p := &peer{name: name, conn: c}
	_, data, err := c.ReadMessage()
	if err != nil {
		return nil, err
	}
	var w frame
	_ = json.Unmarshal(data, &w)
	if w.Type != "welcome" || w.ID == "" {
		return nil, fmt.Errorf("%s: expected welcome, got %s", name, string(data))
	}
	p.id = w.ID
	go func() {
		for {
			_, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			var f frame
			if json.Unmarshal(data, &f) == nil {
				p.mu.Lock()
				p.frames = append(p.frames, f)
				p.mu.Unlock()
			}
		}
	}()
	return p, p.conn.WriteJSON(map[string]any{"type": "join", "room": "smoke", "name": name, "lang": lang})
}

func (p *peer) send(v map[string]any) { _ = p.conn.WriteJSON(v) }

func (p *peer) snapshot() []frame {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]frame(nil), p.frames...)
}

func main() {
	url := os.Getenv("URL")
	if url == "" {
		url = "ws://localhost:3040/ws"
	}
	a, err := dial(url, "A", "hi")
	must(err)
	b, err := dial(url, "B", "ko")
	must(err)
	c, err := dial(url, "C", "ja")
	must(err)
	time.Sleep(400 * time.Millisecond)

	for _, f := range b.snapshot() {
		if f.Type == "presence" {
			names := []string{}
			for _, p := range f.Participants {
				names = append(names, p.Name+":"+p.Lang)
			}
			fmt.Println("presence seen by B:", strings.Join(names, ", "))
		}
	}

	now := time.Now().UnixMilli()
	a.send(map[string]any{"type": "utterance", "key": "k1", "text": "refund API 500 error de raha", "isFinal": false, "clientTs": now})
	time.Sleep(2500 * time.Millisecond)
	a.send(map[string]any{"type": "utterance", "key": "k1", "text": "refund API 500 error de raha hai jab payment ID missing ho", "isFinal": true, "clientTs": now})
	time.Sleep(6 * time.Second)
	b.send(map[string]any{"type": "utterance", "key": "k2", "text": "배포는 이번 주 금요일 오후 3시로 예정되어 있습니다.", "isFinal": true, "clientTs": now})
	time.Sleep(6 * time.Second)

	var gotB, gotA, gotC []frame
	for _, f := range b.snapshot() {
		if (f.Type == "pending" || f.Type == "message") && strings.HasSuffix(f.ID, ":k1") {
			gotB = append(gotB, f)
		}
	}
	for _, f := range a.snapshot() {
		if f.Type == "message" && strings.HasSuffix(f.ID, ":k2") {
			gotA = append(gotA, f)
		}
	}
	for _, f := range c.snapshot() {
		if f.Type == "message" && strings.HasSuffix(f.ID, ":k1") && f.IsFinal {
			gotC = append(gotC, f)
		}
	}
	for _, m := range gotB {
		kind := "live "
		if m.IsFinal {
			kind = "final"
		}
		detail := fmt.Sprintf("%q", m.Original)
		if m.Type == "message" {
			tr, _ := json.Marshal(m.Translations)
			detail = string(tr)
		}
		errText := ""
		if m.Error != nil {
			errText = " " + *m.Error
		}
		fmt.Printf("%-7s id=%s %s src=%s %s%s\n", m.Type, tail(m.ID), kind, m.SourceLang, detail, errText)
	}
	for _, m := range gotA {
		tr, _ := json.Marshal(m.Translations)
		errText := ""
		if m.Error != nil {
			errText = " " + *m.Error
		}
		fmt.Printf("A got     id=%s src=%s %s%s\n", tail(m.ID), m.SourceLang, string(tr), errText)
	}

	msgs, finals := []frame{}, []frame{}
	for _, m := range gotB {
		if m.Type == "message" {
			msgs = append(msgs, m)
			if m.IsFinal {
				finals = append(finals, m)
			}
		}
	}
	sameID := true
	for _, m := range msgs {
		if m.ID != msgs[0].ID {
			sameID = false
		}
	}
	okB := len(msgs) == 2 && len(finals) == 1 && sameID && finals[0].Translations["ko"] != ""
	okA := len(gotA) == 1 && gotA[0].SourceLang == "ko" && gotA[0].Translations["hi"] != ""
	okC := len(gotC) == 1 && gotC[0].Translations["ja"] != ""
	if len(gotC) > 0 {
		tr, _ := json.Marshal(gotC[0].Translations)
		fmt.Printf("C (ja) got  %s\n", string(tr))
	}
	report(okB, "B (ko) live+final same card, Korean received")
	report(okA, "A (hi) received Hindi for Korean input")
	report(okC, "C (ja) received Japanese for the same utterance")
	_ = a.conn.Close()
	_ = b.conn.Close()
	_ = c.conn.Close()
	if !(okA && okB && okC) {
		os.Exit(1)
	}
}

func tail(s string) string {
	if len(s) > 8 {
		return s[len(s)-8:]
	}
	return s
}

func report(ok bool, what string) {
	if ok {
		fmt.Println(what + ": OK")
	} else {
		fmt.Println(what + ": FAILED")
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "smoke test error:", err)
		os.Exit(1)
	}
}
