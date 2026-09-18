// Package hub is the realtime layer: WebSocket rooms, presence and utterance fan-out.
//
// Wire protocol (JSON text frames):
//
//	client -> server  {"type":"join","room","name","lang","partner"}
//	                  {"type":"utterance","key","text","isFinal","clientTs"}
//	server -> client  {"type":"welcome","id"}
//	                  {"type":"presence","room","participants":[...],"provider","httpsPort","inviteBases":[...]}
//	                  {"type":"pending",...}   translation started
//	                  {"type":"message",...}   translation finished (or failed with "error")
package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"live-translator/backend/internal/lang"
	"live-translator/backend/internal/translate"
)

// Translator is what the hub needs from the translation layer.
type Translator interface {
	Translate(ctx context.Context, text, declared string, targets []string) (translate.Result, error)
	Description() string
}

// InviteBase is a base URL the other side can open (public tunnel, LAN https).
type InviteBase struct {
	Kind   string `json:"kind"`
	URL    string `json:"url"`
	AgeMin int    `json:"ageMin,omitempty"`
}

// Participant is the public view of a joined connection.
type Participant struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Lang    string `json:"lang"`
	Partner string `json:"partner"`
}

// Options wires the hub to the rest of the server.
type Options struct {
	Translator  Translator
	HTTPSPort   *int                // nil when no TLS listener
	InviteBases func() []InviteBase // evaluated on every presence broadcast
}

// Hub owns all connections.
type Hub struct {
	opts     Options
	upgrader websocket.Upgrader

	mu      sync.Mutex
	clients map[string]*client
	seq     uint64
}

type client struct {
	id   string
	conn *websocket.Conn
	send chan []byte

	joined  bool
	seq     uint64
	room    string
	name    string
	lang    string
	partner string
}

// New creates a hub.
func New(opts Options) *Hub {
	return &Hub{
		opts:    opts,
		clients: map[string]*client{},
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			// The page may be served from the Next dev server on another port.
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

// ---- inbound / outbound frames -------------------------------------------------------------

type inbound struct {
	Type     string          `json:"type"`
	Room     string          `json:"room"`
	Name     string          `json:"name"`
	Lang     string          `json:"lang"`
	Partner  string          `json:"partner"`
	Key      string          `json:"key"`
	Text     string          `json:"text"`
	IsFinal  *bool           `json:"isFinal"`
	ClientTs json.RawMessage `json:"clientTs"`
}

type welcomeMsg struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type presenceMsg struct {
	Type         string        `json:"type"`
	Room         string        `json:"room"`
	Participants []Participant `json:"participants"`
	Provider     string        `json:"provider"`
	HTTPSPort    *int          `json:"httpsPort"`
	InviteBases  []InviteBase  `json:"inviteBases"`
}

type pendingMsg struct {
	Type         string   `json:"type"`
	ID           string   `json:"id"`
	FromID       string   `json:"fromId"`
	From         string   `json:"from"`
	DeclaredLang string   `json:"declaredLang"`
	Original     string   `json:"original"`
	IsFinal      bool     `json:"isFinal"`
	Targets      []string `json:"targets"`
}

type messageMsg struct {
	Type         string            `json:"type"`
	ID           string            `json:"id"`
	FromID       string            `json:"fromId"`
	From         string            `json:"from"`
	DeclaredLang string            `json:"declaredLang"`
	SourceLang   string            `json:"sourceLang"`
	Original     string            `json:"original"`
	Translations map[string]string `json:"translations"`
	Error        *string           `json:"error"`
	IsFinal      bool              `json:"isFinal"`
	Ms           int64             `json:"ms"`
	ClientTs     json.RawMessage   `json:"clientTs"`
	Provider     *string           `json:"provider"`
	Ts           int64             `json:"ts"`
}

// ---- connection lifecycle -----------------------------------------------------------------

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = 25 * time.Second
	maxFrame   = 64 << 10
)

// ServeHTTP upgrades the request and runs the connection.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[ws] upgrade failed: %v", err)
		return
	}
	c := &client{id: newID(), conn: conn, send: make(chan []byte, 64)}

	h.mu.Lock()
	h.clients[c.id] = c
	h.mu.Unlock()

	go c.writeLoop()
	c.enqueue(mustJSON(welcomeMsg{Type: "welcome", ID: c.id}))
	h.readLoop(c)
}

func (h *Hub) readLoop(c *client) {
	defer h.remove(c)
	c.conn.SetReadLimit(maxFrame)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error { return c.conn.SetReadDeadline(time.Now().Add(pongWait)) })
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		var in inbound
		if err := json.Unmarshal(data, &in); err != nil {
			continue
		}
		switch in.Type {
		case "join":
			h.join(c, in)
		case "utterance":
			h.utterance(c, in)
		}
	}
}

func (c *client) writeLoop() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// enqueue is non-blocking: a client that cannot keep up loses frames instead of stalling the room.
// Callers hold h.mu (or are the connection's own goroutine before removal), so the channel is open.
func (c *client) enqueue(b []byte) {
	select {
	case c.send <- b:
	default:
		log.Printf("[ws] %s slow, frame dropped", c.id)
	}
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	if _, ok := h.clients[c.id]; !ok {
		h.mu.Unlock()
		return
	}
	delete(h.clients, c.id)
	close(c.send)
	room, joined := c.room, c.joined
	h.mu.Unlock()
	if joined {
		h.presence(room)
	}
}

// ---- handlers -----------------------------------------------------------------------------

func clip(s, def string, n int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (h *Hub) join(c *client, in inbound) {
	l := lang.Normalize(in.Lang, "hi")
	p := lang.Normalize(in.Partner, lang.DefaultPartner(l))
	if p == l {
		p = lang.DefaultPartner(l)
	}
	h.mu.Lock()
	oldRoom, wasJoined := c.room, c.joined
	c.room = clip(in.Room, "demo", 40)
	c.name = clip(in.Name, "Guest", 40)
	c.lang, c.partner = l, p
	if !c.joined {
		h.seq++
		c.seq = h.seq
		c.joined = true
	}
	newRoom := c.room
	h.mu.Unlock()

	if wasJoined && oldRoom != newRoom {
		h.presence(oldRoom)
	}
	h.presence(newRoom)
}

func (h *Hub) utterance(c *client, in inbound) {
	text := strings.TrimSpace(in.Text)
	h.mu.Lock()
	joined, room, name, myLang, partner := c.joined, c.room, c.name, c.lang, c.partner
	h.mu.Unlock()
	if !joined || text == "" {
		return
	}
	isFinal := in.IsFinal == nil || *in.IsFinal
	key := in.Key
	if key == "" {
		key = time.Now().Format("20060102150405.000")
	}
	id := c.id + ":" + key

	// Targets: languages of the other people in the room; alone, the partner language.
	targets := []string{}
	seen := map[string]bool{}
	for _, p := range h.roster(room) {
		if p.ID == c.id || p.Lang == myLang || seen[p.Lang] {
			continue
		}
		seen[p.Lang] = true
		targets = append(targets, p.Lang)
	}
	if len(targets) == 0 {
		targets = []string{partner}
	}

	h.broadcast(room, mustJSON(pendingMsg{
		Type: "pending", ID: id, FromID: c.id, From: name, DeclaredLang: myLang, Original: text, IsFinal: isFinal, Targets: targets,
	}))

	// Translation is network-bound; do not block the read loop.
	go func() {
		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		result, err := h.opts.Translator.Translate(ctx, text, myLang, targets)
		ms := time.Since(started).Milliseconds()

		out := messageMsg{
			Type: "message", ID: id, FromID: c.id, From: name, DeclaredLang: myLang,
			SourceLang: myLang, Original: text, Translations: map[string]string{},
			IsFinal: isFinal, Ms: ms, ClientTs: in.ClientTs, Ts: time.Now().UnixMilli(),
		}
		if err != nil {
			msg := err.Error()
			out.Error = &msg
		} else {
			out.SourceLang = result.Detected
			out.Translations = result.Translations
			prov := result.Provider
			out.Provider = &prov
		}
		h.broadcast(room, mustJSON(out))

		kind := "live "
		if isFinal {
			kind = "final"
		}
		prov := "-"
		if out.Provider != nil {
			prov = *out.Provider
		}
		tr, _ := json.Marshal(out.Translations)
		errText := ""
		if err != nil {
			errText = " ERROR " + err.Error()
		}
		log.Printf("[%s] %s set=%s detected=%s -> %s %s %dms via %s | %s => %s%s",
			room, name, myLang, out.SourceLang, strings.Join(targets, ","), kind, ms, prov, text, tr, errText)
	}()
}

// ---- rooms --------------------------------------------------------------------------------

func (h *Hub) roster(room string) []Participant {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rosterLocked(room)
}

func (h *Hub) rosterLocked(room string) []Participant {
	type row struct {
		seq uint64
		p   Participant
	}
	rows := []row{}
	for _, c := range h.clients {
		if c.joined && c.room == room {
			rows = append(rows, row{c.seq, Participant{ID: c.id, Name: c.name, Lang: c.lang, Partner: c.partner}})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].seq < rows[j].seq })
	out := make([]Participant, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.p)
	}
	return out
}

func (h *Hub) presence(room string) {
	var bases []InviteBase
	if h.opts.InviteBases != nil {
		bases = h.opts.InviteBases()
	}
	if bases == nil {
		bases = []InviteBase{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	msg := mustJSON(presenceMsg{
		Type: "presence", Room: room, Participants: h.rosterLocked(room),
		Provider: h.opts.Translator.Description(), HTTPSPort: h.opts.HTTPSPort, InviteBases: bases,
	})
	h.broadcastLocked(room, msg)
}

func (h *Hub) broadcast(room string, msg []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.broadcastLocked(room, msg)
}

func (h *Hub) broadcastLocked(room string, msg []byte) {
	for _, c := range h.clients {
		if c.joined && c.room == room {
			c.enqueue(msg)
		}
	}
}

// Count reports connected sockets (for /health).
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
