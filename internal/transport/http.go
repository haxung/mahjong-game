package transport

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"mahjong/internal/backend"
	"mahjong/internal/observability"
	api "mahjong/pkg/engineapi"
)

type credential struct {
	User    string
	Expires time.Time
	Window  time.Time
	Count   int
}
type peer struct {
	conn    *websocket.Conn
	gate    sync.Mutex
	cancel  context.CancelFunc
	retired bool
}
type Server struct {
	observer    *observability.Observer
	closed      bool
	Host        *backend.Host
	DevLogin    bool
	mu          sync.Mutex
	tokens      map[[32]byte]*credential
	connections map[string]*peer
}

type Option func(*Server)

func WithObservability(o *observability.Observer) Option { return func(s *Server) { s.observer = o } }
func New(h *backend.Host, dev bool, options ...Option) *Server {
	s := &Server{Host: h, DevLogin: dev, tokens: map[[32]byte]*credential{}, connections: map[string]*peer{}}
	for _, option := range options {
		option(s)
	}
	return s
}
func (s *Server) command(ctx context.Context, user string, q backend.Request) backend.Response {
	out := s.Host.Do(ctx, user, q)
	if s.observer != nil {
		s.observer.Command(ctx, q.Type, out.Code)
	}
	return out
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, err error) {
	c := "SERVICE_UNAVAILABLE"
	var e *api.Error
	if errors.As(err, &e) {
		c = e.Code
	}
	reply(w, 400, backend.Response{Code: c})
}
func read(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	return decodeJSON(r.Body, v)
}
func decodeJSON(reader io.Reader, v any) error {
	d := json.NewDecoder(reader)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]string{"status": "ok"}) })
	m.HandleFunc("POST /v1/dev/login", s.login)
	m.HandleFunc("GET /v1/engines", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) { reply(w, 200, s.Host.Catalog()) }))
	m.HandleFunc("POST /v1/rooms/resolve", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		var q struct {
			JoinCode string `json:"join_code"`
		}
		if read(w, r, &q) != nil {
			reply(w, 400, backend.Response{Code: "INVALID_PARAMETERS"})
			return
		}
		preview, err := s.Host.ResolveRoom(r.Context(), user, q.JoinCode)
		if err != nil {
			failure(w, err)
			return
		}
		reply(w, 200, preview)
	}))
	m.HandleFunc("POST /v1/commands", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		var q backend.Request
		if read(w, r, &q) != nil {
			reply(w, 400, backend.Response{Code: "INVALID_PARAMETERS"})
			return
		}
		reply(w, 200, s.command(r.Context(), user, q))
	}))
	m.HandleFunc("POST /v1/presence", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		reply(w, 200, map[string]bool{"online": true})
	}))
	m.HandleFunc("GET /v1/snapshot", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		v, e := s.Host.Snapshot(r.Context(), user)
		if e != nil {
			failure(w, e)
			return
		}
		reply(w, 200, v)
	}))
	m.HandleFunc("GET /v1/audit/{session}", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		var anchor *backend.AuditAnchor
		revision, hash := r.URL.Query().Get("revision"), r.URL.Query().Get("record_digest")
		if revision != "" || hash != "" {
			n, err := strconv.ParseUint(revision, 10, 64)
			if err != nil || hash == "" {
				reply(w, 400, backend.Response{Code: "INVALID_PARAMETERS"})
				return
			}
			anchor = &backend.AuditAnchor{Revision: n, RecordDigest: hash}
		}
		report, err := s.Host.Audit(r.Context(), user, r.PathValue("session"), anchor)
		if err != nil {
			failure(w, err)
			return
		}
		reply(w, 200, report)
	}))
	m.HandleFunc("GET /v1/verification/{session}", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		v, err := s.Host.Verification(r.Context(), user, r.PathValue("session"))
		if err != nil {
			failure(w, err)
			return
		}
		reply(w, 200, v)
	}))
	m.HandleFunc("GET /v1/records", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		v, e := s.Host.Records(r.Context(), user)
		if e != nil {
			failure(w, e)
			return
		}
		reply(w, 200, v)
	}))
	m.HandleFunc("GET /v1/review/{session}/hands", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		hands, err := s.Host.ReviewHands(r.Context(), user, r.PathValue("session"))
		if err != nil {
			failure(w, err)
			return
		}
		reply(w, 200, hands)
	}))
	m.HandleFunc("GET /v1/review/{session}", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		mode := r.URL.Query().Get("mode")
		if mode == "" {
			mode = "all"
		}
		from, limit := 0, 32
		var err error
		if value := r.URL.Query().Get("from"); value != "" {
			from, err = strconv.Atoi(value)
		}
		if err == nil {
			if value := r.URL.Query().Get("limit"); value != "" {
				limit, err = strconv.Atoi(value)
			}
		}
		if err != nil {
			reply(w, 400, backend.Response{Code: "INVALID_PARAMETERS"})
			return
		}
		page, err := s.Host.Review(r.Context(), user, r.PathValue("session"), r.URL.Query().Get("hand_id"), mode, from, limit)
		if err != nil {
			failure(w, err)
			return
		}
		reply(w, 200, page)
	}))
	m.HandleFunc("GET /v1/replay/{session}/{step}", s.authorize(func(w http.ResponseWriter, r *http.Request, user string) {
		step, e := strconv.Atoi(r.PathValue("step"))
		if e != nil {
			reply(w, 400, backend.Response{Code: "INVALID_PARAMETERS"})
			return
		}
		v, e := s.Host.Replay(r.Context(), user, r.PathValue("session"), step)
		if e != nil {
			failure(w, e)
			return
		}
		reply(w, 200, v)
	}))
	m.HandleFunc("GET /v1/ws", s.ws)
	return m
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.DevLogin {
		http.NotFound(w, r)
		return
	}
	var q struct {
		User string `json:"user"`
	}
	if read(w, r, &q) != nil || q.User == "" || backend.IsBotUser(q.User) || len(q.User) > 64 || strings.ContainsRune(q.User, 0) {
		reply(w, 400, backend.Response{Code: "INVALID_PARAMETERS"})
		return
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		failure(w, err)
		return
	}
	token := hex.EncodeToString(raw[:])
	expires := time.Now().Add(12 * time.Hour)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		reply(w, 503, backend.Response{Code: "SERVICE_UNAVAILABLE"})
		return
	}
	for k, v := range s.tokens {
		if time.Now().After(v.Expires) {
			delete(s.tokens, k)
		}
	}
	if len(s.tokens) >= 10000 {
		s.mu.Unlock()
		reply(w, 429, backend.Response{Code: "RATE_LIMITED"})
		return
	}
	s.tokens[sha256.Sum256([]byte(token))] = &credential{User: q.User, Expires: expires}
	s.mu.Unlock()
	reply(w, 200, map[string]any{"token": token, "expires_at": expires, "user": q.User})
}
func (s *Server) identify(token string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.tokens[sha256.Sum256([]byte(token))]
	if s.closed || c == nil || time.Now().After(c.Expires) {
		return "", false
	}
	return c.User, true
}
func (s *Server) allowed(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.tokens[sha256.Sum256([]byte(token))]
	if s.closed || c == nil || time.Now().After(c.Expires) {
		return false
	}
	if time.Since(c.Window) >= time.Minute {
		c.Window = time.Now()
		c.Count = 0
	}
	c.Count++
	return c.Count <= 240
}
func (s *Server) authorize(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, ok := s.identify(token)
		if !ok {
			reply(w, 401, backend.Response{Code: "UNAUTHENTICATED"})
			return
		}
		if !s.allowed(token) {
			reply(w, 429, backend.Response{Code: "RATE_LIMITED"})
			return
		}
		s.Host.TouchPresence(user)
		next(w, r, user)
	}
}
func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	c, err := (&websocket.Upgrader{HandshakeTimeout: 5 * time.Second}).Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	c.SetReadLimit(64 << 10)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var auth struct {
		Protocol string `json:"protocol_version"`
		Token    string `json:"token"`
	}
	if c.ReadJSON(&auth) != nil || auth.Protocol != backend.ProtocolVersion {
		return
	}
	user, ok := s.identify(auth.Token)
	if !ok {
		return
	}
	connectionCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	connection := &peer{conn: c, cancel: cancel}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	old := s.connections[user]
	s.connections[user] = connection
	s.mu.Unlock()
	if old != nil {
		old.cancel()
		_ = old.conn.Close()
		old.gate.Lock()
		old.retired = true
		old.gate.Unlock()
	}
	defer func() {
		s.mu.Lock()
		if s.connections[user] == connection {
			delete(s.connections, user)
		}
		s.mu.Unlock()
	}()
	current := func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.connections[user] == connection }
	commands := make(chan backend.Request)
	done := make(chan struct{})
	defer close(done)
	s.Host.TouchPresence(user)
	c.SetPongHandler(func(string) error {
		s.Host.TouchPresence(user)
		return c.SetReadDeadline(time.Now().Add(60 * time.Second))
	})
	_ = c.SetReadDeadline(time.Now().Add(60 * time.Second))
	go func() {
		defer close(commands)
		for {
			var q backend.Request
			_, raw, err := c.ReadMessage()
			if err != nil {
				return
			}
			if decodeJSON(bytes.NewReader(raw), &q) != nil {
				return
			}
			select {
			case commands <- q:
			case <-done:
				return
			}
		}
	}()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	var sequence uint64
	last := ""
	write := func(v any) error { _ = c.SetWriteDeadline(time.Now().Add(5 * time.Second)); return c.WriteJSON(v) }
	snapshot := func() error {
		v, err := s.Host.Snapshot(connectionCtx, user)
		if err != nil {
			return err
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if string(b) == last {
			return nil
		}
		sequence++
		last = string(b)
		return write(map[string]any{"type": "snapshot", "sequence": sequence, "data": v})
	}
	if snapshot() != nil {
		return
	}
	for {
		select {
		case q, ok := <-commands:
			if !ok || !current() {
				return
			}
			if !s.allowed(auth.Token) {
				_ = write(backend.Response{Code: "RATE_LIMITED"})
				return
			}
			connection.gate.Lock()
			if connection.retired || !current() {
				connection.gate.Unlock()
				return
			}
			s.Host.TouchPresence(user)
			out := s.command(connectionCtx, user, q)
			connection.gate.Unlock()
			if write(out) != nil || snapshot() != nil {
				return
			}
		case <-ticker.C:
			if !current() {
				return
			}
			if _, ok := s.identify(auth.Token); !ok {
				return
			}
			if snapshot() != nil {
				return
			}
		case <-ping.C:
			if c.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	peers := s.connections
	s.connections = map[string]*peer{}
	s.mu.Unlock()
	for _, p := range peers {
		p.cancel()
		_ = p.conn.Close()
	}
}
