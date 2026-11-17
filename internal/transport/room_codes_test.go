package transport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mahjong/internal/backend"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
)

func TestRoomCodePreviewAndConfirmedJoin(t *testing.T) {
	host, err := backend.New(&memory.Store{}, &testengine.Engine{ID: "codes"})
	if err != nil {
		t.Fatal(err)
	}
	server := New(host, true)
	defer server.Close()
	handler := server.Handler()
	post := func(path, token, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	login := post("/v1/dev/login", "", `{"user":"bob"}`)
	var credentials struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &credentials); err != nil {
		t.Fatal(err)
	}
	created := host.Do(context.Background(), "alice", backend.Request{Protocol: "v1.0.0", ID: "create", Type: "room.create", Engine: "codes"})
	var room backend.Room
	if created.Code != "OK" {
		t.Fatal(created)
	}
	if err := json.Unmarshal(created.Data, &room); err != nil {
		t.Fatal(err)
	}
	body := `{"join_code":"` + room.JoinCode + `"}`
	if w := post("/v1/rooms/resolve", "", body); w.Code != 401 {
		t.Fatal("anonymous preview", w.Code)
	}
	for _, invalid := range []string{`{}`, `{"join_code":"1234"}`, `{"join_code":"１２３４５６"}`, `{"join_code":"123456","extra":1}`} {
		w := post("/v1/rooms/resolve", credentials.Token, invalid)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "INVALID_PARAMETERS") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w := post("/v1/rooms/resolve", credentials.Token, body)
	var preview backend.RoomPreview
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil || w.Code != 200 || preview.RoomID != room.ID || preview.JoinCode != room.JoinCode || !preview.Joinable || preview.Count != 1 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	for _, private := range []string{"binding", "members", "token", "session_id", "hand"} {
		if strings.Contains(w.Body.String(), `"`+private+`"`) {
			t.Fatal("preview leaked field", private)
		}
	}
	snap, err := host.Snapshot(context.Background(), "bob")
	if err != nil || len(snap.Rooms) != 0 {
		t.Fatal("preview occupied a seat", err)
	}
	q := backend.Request{Protocol: "v1.0.0", ID: "join", Type: "room.join", RoomID: preview.RoomID, JoinCode: preview.JoinCode}
	encoded, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	w = post("/v1/commands", credentials.Token, string(encoded))
	var out backend.Response
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Code != "OK" {
		t.Fatal(w.Body.String(), err)
	}
	snap, err = host.Snapshot(context.Background(), "bob")
	if err != nil || len(snap.Rooms) != 1 || snap.Rooms[0].ID != room.ID {
		t.Fatal("confirmed join failed", err)
	}
}
