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

func TestAuditHTTPAuthorizationAndAnchors(t *testing.T) {
	host, err := backend.New(&memory.Store{}, &testengine.Engine{ID: "audit-http"})
	if err != nil {
		t.Fatal(err)
	}
	server := New(host, true)
	defer server.Close()
	handler := server.Handler()
	login := func(user string) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/v1/dev/login", strings.NewReader(`{"user":"`+user+`"}`))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		var result struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || result.Token == "" {
			t.Fatal("login failed", err)
		}
		return result.Token
	}
	alice, eve := login("alice"), login("eve")
	do := func(user, kind string) backend.Response {
		t.Helper()
		response := host.Do(context.Background(), user, backend.Request{Protocol: "v1.0.0", ID: user + kind, Type: kind, Engine: "audit-http"})
		if response.Code != "OK" {
			t.Fatal(response.Code)
		}
		return response
	}
	created := do("alice", "room.create")
	var room backend.Room
	if err = json.Unmarshal(created.Data, &room); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ user, kind string }{{"bob", "room.join"}, {"alice", "room.ready"}, {"bob", "room.ready"}, {"alice", "room.start"}} {
		joinCode := ""
		if item.kind == "room.join" {
			joinCode = room.JoinCode
		}
		response := host.Do(context.Background(), item.user, backend.Request{JoinCode: joinCode, Protocol: "v1.0.0", ID: item.user + item.kind, Type: item.kind, RoomID: room.ID})
		if response.Code != "OK" {
			t.Fatal(response.Code)
		}
	}
	snapshot, err := host.Snapshot(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	sid := snapshot.Views[0].SessionID
	get := func(path, token string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	path := "/v1/audit/" + sid
	if response := get(path, ""); response.Code != http.StatusUnauthorized {
		t.Fatal("anonymous audit allowed")
	}
	response := get(path, alice)
	var report backend.AuditReport
	if err = json.Unmarshal(response.Body.Bytes(), &report); err != nil || response.Code != 200 || report.Revision != 1 || len(report.RecordDigest) != 64 || report.HistoryScope != "session" || report.CheckedFromRevision != 1 {
		t.Fatal("audit failed", response.Code, err)
	}
	if strings.Contains(response.Body.String(), "never-broadcast") || strings.Contains(response.Body.String(), `"seed"`) {
		t.Fatal("private audit data exposed")
	}
	response = get(path+"?revision=1&record_digest="+report.RecordDigest, alice)
	if response.Code != 200 {
		t.Fatal("retained prefix rejected")
	}
	for _, suffix := range []string{"?revision=bad&record_digest=x", "?revision=1", "?record_digest=x"} {
		if response = get(path+suffix, alice); response.Code != 400 {
			t.Fatal("invalid query accepted", suffix)
		}
	}
	response = get(path, eve)
	var refused backend.Response
	if err = json.Unmarshal(response.Body.Bytes(), &refused); err != nil || refused.Code != "FORBIDDEN" {
		t.Fatal("nonparticipant audited", err)
	}
}
