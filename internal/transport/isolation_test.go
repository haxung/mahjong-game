package transport

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"mahjong/internal/backend"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
)

type blockedRule struct {
	api.Engine
	entered chan struct{}
	resume  chan struct{}
}

func (e *blockedRule) Handle(v api.State, in api.Input) (api.Transition, error) {
	if in.Kind == "player_action" {
		close(e.entered)
		<-e.resume
	}
	return e.Engine.Handle(v, in)
}
func TestSlowCommandDoesNotBlockAuthenticationOrClose(t *testing.T) {
	e := &blockedRule{Engine: &testengine.Engine{ID: "slow"}, entered: make(chan struct{}), resume: make(chan struct{})}
	h, err := backend.New(&memory.Store{}, e)
	if err != nil {
		t.Fatal(err)
	}
	s := New(h, true)
	handler := s.Handler()
	ctx := context.Background()
	seq := 0
	command := func(user string, q backend.Request) backend.Response {
		t.Helper()
		seq++
		q.ID = strings.Repeat("x", seq)
		q.Protocol = "v1.0.0"
		out := h.Do(ctx, user, q)
		if out.Code != "OK" {
			t.Fatal(out)
		}
		return out
	}
	out := command("alice", backend.Request{Type: "room.create", Engine: "slow"})
	var room backend.Room
	if err = json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	command("bob", backend.Request{Type: "room.join", RoomID: room.ID, JoinCode: room.JoinCode})
	for _, u := range []string{"alice", "bob"} {
		command(u, backend.Request{Type: "room.ready", RoomID: room.ID})
	}
	out = command("alice", backend.Request{Type: "room.start", RoomID: room.ID})
	if err = json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	login := func(user string) string {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/dev/login", strings.NewReader(`{"user":"`+user+`"}`)))
		var response struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &response)
		return response.Token
	}
	token := login("alice")
	if token == "" {
		t.Fatal("login")
	}
	listener := &pipeListener{connections: make(chan net.Conn), done: make(chan struct{})}
	server := &http.Server{Handler: handler}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		client, accepted := net.Pipe()
		select {
		case listener.connections <- accepted:
			return client, nil
		case <-ctx.Done():
			_ = client.Close()
			_ = accepted.Close()
			return nil, ctx.Err()
		}
	}
	c, res, err := (&websocket.Dialer{NetDialContext: dial}).Dial("ws://backend.test/v1/ws", nil)
	if err != nil {
		if res != nil {
			_ = res.Body.Close()
		}
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err = c.WriteJSON(map[string]string{"protocol_version": "v1.0.0", "token": token}); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err = c.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	if err = c.WriteJSON(backend.Request{Protocol: "v1.0.0", ID: "slow-action", Type: "game.action", RoomID: room.ID, SessionID: room.SessionID, DecisionID: "d0", ActionID: "take"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		select {
		case <-e.resume:
		default:
			close(e.resume)
		}
	})
	select {
	case <-e.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("command not blocked")
	}
	authenticated := make(chan string, 1)
	go func() { authenticated <- login("carol") }()
	select {
	case token := <-authenticated:
		if token == "" {
			t.Fatal("authentication failed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("global authentication lock held during command")
	}
	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("close waited for rule computation")
	}
	close(e.resume)
}
