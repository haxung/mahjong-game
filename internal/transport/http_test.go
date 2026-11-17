package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"mahjong/internal/observability"

	"mahjong/internal/backend"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
)

func TestHTTPAndWebSocket(t *testing.T) {
	h, err := backend.New(&memory.Store{}, &testengine.Engine{ID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	o, err := observability.New(zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = o.Shutdown(context.Background()) }()
	s := New(h, true, WithObservability(o))
	listener := &pipeListener{connections: make(chan net.Conn), done: make(chan struct{})}
	server := &http.Server{Handler: o.Handler(s.Handler())}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	dialContext := func(ctx context.Context, _, _ string) (net.Conn, error) {
		client, accepted := net.Pipe()
		select {
		case listener.connections <- accepted:
			return client, nil
		case <-ctx.Done():
			_ = client.Close()
			_ = accepted.Close()
			return nil, ctx.Err()
		case <-listener.done:
			_ = client.Close()
			_ = accepted.Close()
			return nil, net.ErrClosed
		}
	}
	transport := &http.Transport{DialContext: dialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	baseURL := "http://backend.test"
	post := func(path, token, body string) (int, []byte) {
		t.Helper()
		r, err := http.NewRequest(http.MethodPost, baseURL+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, b
	}
	if status, _ := post("/v1/commands", "", `{}`); status != 401 {
		t.Fatal("missing authentication")
	}
	_, body := post("/v1/dev/login", "", `{"user":"alice"}`)
	var login struct {
		Token string `json:"token"`
	}
	if err = json.Unmarshal(body, &login); err != nil || login.Token == "" {
		t.Fatal("login", string(body))
	}
	if status, _ := post("/v1/commands", login.Token, `{"request_id":"x","unknown":1}`); status != 400 {
		t.Fatal("unknown field accepted")
	}
	_, body = post("/v1/commands", login.Token, `{"protocol_version":"1","request_id":"unsupported","type":"room.create","engine_id":"test"}`)
	var unsupported backend.Response
	if err = json.Unmarshal(body, &unsupported); err != nil || unsupported.Code != "VERSION_UNSUPPORTED" {
		t.Fatal("development protocol accepted", string(body), err)
	}
	invalid, res, err := (&websocket.Dialer{NetDialContext: dialContext}).Dial("ws://backend.test/v1/ws", nil)
	if err != nil {
		if res != nil {
			_ = res.Body.Close()
		}
		t.Fatal(err)
	}
	defer func() { _ = invalid.Close() }()
	if err = invalid.WriteJSON(map[string]string{"protocol_version": "1", "token": login.Token}); err != nil {
		t.Fatal(err)
	}
	_ = invalid.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err = invalid.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseAbnormalClosure) {
		t.Fatal("unsupported WS authentication was not rejected", err)
	}
	_, body = post("/v1/commands", login.Token, `{"protocol_version":"v1.0.0","request_id":"create","type":"room.create","engine_id":"test"}`)
	var created backend.Response
	if err = json.Unmarshal(body, &created); err != nil || created.Code != "OK" {
		t.Fatal(string(body))
	}
	dial := func() *websocket.Conn {
		t.Helper()
		c, res, err := (&websocket.Dialer{NetDialContext: dialContext}).Dial("ws://backend.test/v1/ws", nil)
		if err != nil {
			if res != nil {
				_ = res.Body.Close()
			}
			t.Fatal(err)
		}
		if err = c.WriteJSON(map[string]string{"protocol_version": "v1.0.0", "token": login.Token}); err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		var snapshot map[string]any
		if err = c.ReadJSON(&snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot["type"] != "snapshot" || snapshot["sequence"] != float64(1) {
			t.Fatal(snapshot)
		}
		return c
	}
	first := dial()
	defer func() { _ = first.Close() }()
	second := dial()
	defer func() { _ = second.Close() }()
	if _, _, err = first.ReadMessage(); err == nil {
		t.Fatal("old connection survived replacement")
	}
	if err = second.WriteJSON(backend.Request{Protocol: "v1.0.0", ID: "repeated", Type: "room.create", Engine: "test"}); err != nil {
		t.Fatal(err)
	}
	var response backend.Response
	if err = second.ReadJSON(&response); err != nil {
		t.Fatal(err)
	}
	if response.Code != "ALREADY_OCCUPIED" {
		t.Fatal(response)
	}
}
func TestLoginDisabledAndLimits(t *testing.T) {
	h, _ := backend.New(&memory.Store{})
	s := New(h, false)
	r := httptest.NewRequest(http.MethodPost, "/v1/dev/login", strings.NewReader(`{"user":"alice"}`))
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal("dev identity enabled")
	}
	s = New(h, true)
	r = httptest.NewRequest(http.MethodPost, "/v1/dev/login", strings.NewReader(`{"user":"alice"}`))
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	var token struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &token); err != nil {
		t.Fatal(err)
	}
	for range 240 {
		if !s.allowed(token.Token) {
			t.Fatal("early rate limit")
		}
	}
	if s.allowed(token.Token) {
		t.Fatal("limit not enforced")
	}
	if _, err := h.Snapshot(context.Background(), ""); err == nil {
		t.Fatal("anonymous snapshot")
	}
}

type pipeListener struct {
	connections chan net.Conn
	done        chan struct{}
	once        sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.connections:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "backend.test" }

func TestBotIdentityCannotLogin(t *testing.T) {
	h, err := backend.New(&memory.Store{}, &testengine.Engine{ID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	server := New(h, true)
	defer server.Close()
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, httptest.NewRequest("POST", "/v1/dev/login", strings.NewReader(`{"user":"bot/forged"}`)))
	if response.Code != 400 {
		t.Fatal("reserved identity received token", response.Code)
	}
}
