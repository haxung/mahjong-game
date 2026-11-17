package transport

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mahjong/internal/backend"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
)

func TestPresenceRequiresAuthentication(t *testing.T) {
	h, err := backend.New(&memory.Store{}, &testengine.Engine{ID: "presence"})
	if err != nil {
		t.Fatal(err)
	}
	s := New(h, true)
	handler := s.Handler()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/presence", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatal(response.Code)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/dev/login", strings.NewReader(`{"user":"alice"}`)))
	var login struct {
		Token string `json:"token"`
	}
	if err = json.Unmarshal(response.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/presence", nil)
	request.Header.Set("Authorization", "Bearer "+login.Token)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"online":true`) {
		t.Fatal(response.Code, response.Body.String())
	}
}
