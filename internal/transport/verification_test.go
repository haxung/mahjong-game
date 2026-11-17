package transport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mahjong/internal/backend"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
)

func TestVerificationAndReviewHTTPGate(t *testing.T) {
	host, err := backend.New(&memory.Store{}, &testengine.Engine{ID: "proof"})
	if err != nil {
		t.Fatal(err)
	}
	server := New(host, true)
	handler := server.Handler()
	request := func(method, path, token, body string) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Body.Bytes()
	}
	login := func(user string) string {
		t.Helper()
		body := request(http.MethodPost, "/v1/dev/login", "", `{"user":"`+user+`"}`)
		var result struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(body, &result); err != nil || result.Token == "" {
			t.Fatal("login failed")
		}
		return result.Token
	}
	alice, bob, eve := login("alice"), login("bob"), login("eve")
	seq := 0
	command := func(token string, q backend.Request) backend.Response {
		t.Helper()
		seq++
		q.Protocol = "v1.0.0"
		q.ID = fmt.Sprint(seq)
		body, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		response := request(http.MethodPost, "/v1/commands", token, string(body))
		var result backend.Response
		if err = json.Unmarshal(response, &result); err != nil || result.Code != "OK" {
			t.Fatalf("command rejected: %s", response)
		}
		return result
	}
	out := command(alice, backend.Request{Type: "room.create", Engine: "proof"})
	var room backend.Room
	if err = json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	command(bob, backend.Request{Type: "room.join", RoomID: room.ID, JoinCode: room.JoinCode})
	for _, token := range []string{alice, bob} {
		command(token, backend.Request{Type: "room.ready", RoomID: room.ID})
	}
	out = command(alice, backend.Request{Type: "room.start", RoomID: room.ID})
	if err = json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	path := "/v1/verification/" + room.SessionID
	body := request(http.MethodGet, path, alice, "")
	var rejected backend.Response
	if err = json.Unmarshal(body, &rejected); err != nil || rejected.Code != "VERIFICATION_NOT_AVAILABLE" || strings.Contains(string(body), "seed") {
		t.Fatal("early verification response leaked", string(body))
	}
	reviewPath := "/v1/review/" + room.SessionID + "?hand_id=" + room.SessionID + "/hand/1"
	denied := request(http.MethodGet, reviewPath, alice, "")
	if json.Unmarshal(denied, &rejected) != nil || rejected.Code != "REPLAY_NOT_AVAILABLE" || strings.Contains(string(denied), "private") {
		t.Fatal("early full replay", string(denied))
	}
	for i, token := range []string{alice, bob} {
		command(token, backend.Request{Type: "game.action", RoomID: room.ID, SessionID: room.SessionID, DecisionID: fmt.Sprint("d", i), ActionID: "take"})
	}
	body = request(http.MethodGet, path, alice, "")
	var result backend.Verification
	if err = json.Unmarshal(body, &result); err != nil || len(result.Materials) != 1 || len(result.Materials[0].Seed) != 32 {
		t.Fatal("missing completed proof", err)
	}
	body = request(http.MethodGet, path, eve, "")
	if err = json.Unmarshal(body, &rejected); err != nil || rejected.Code != "FORBIDDEN" || strings.Contains(string(body), "seed") {
		t.Fatal("outsider received proof")
	}
	pageBody := request(http.MethodGet, reviewPath+"&from=1&limit=1", alice, "")
	var page backend.ReviewPage
	if err = json.Unmarshal(pageBody, &page); err != nil || page.Mode != "all" || len(page.Frames) != 1 || page.Frames[0].Step != 1 || len(page.Frames[0].Views) != 2 {
		t.Fatal("review route", err, string(pageBody))
	}
	denied = request(http.MethodGet, reviewPath, eve, "")
	if json.Unmarshal(denied, &rejected) != nil || rejected.Code != "FORBIDDEN" || strings.Contains(string(denied), "private") {
		t.Fatal("outsider replay", string(denied))
	}
	denied = request(http.MethodGet, reviewPath+"&from=x", alice, "")
	if json.Unmarshal(denied, &rejected) != nil || rejected.Code != "INVALID_PARAMETERS" {
		t.Fatal("bad review page", string(denied))
	}

}
