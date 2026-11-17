package observability

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mahjong/internal/backend"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestMetricsAndRedaction(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	o, err := New(zap.New(core))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = o.Shutdown(context.Background()) }()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/replay/{session}/{step}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400) })
	handler := o.Handler(mux)
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/replay/SECRET/0?token=SECRET", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("SECRET", "/SECRET", nil))
	o.Command(context.Background(), "SECRET", "OK")
	o.SchedulerFailure(context.Background(), context.DeadlineExceeded)
	r := httptest.NewRecorder()
	handler.ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	body := r.Body.String()
	for _, want := range []string{"mahjong_http_requests_total", "mahjong_commands_total", "mahjong_scheduler_errors_total", "go_goroutines", `route="GET /v1/replay/{session}/{step}"`, `command="unknown"`, `method="OTHER"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing metric %s", want)
		}
	}
	if strings.Contains(body, "SECRET") {
		t.Fatal("sensitive metric label")
	}
	for _, entry := range logs.All() {
		if strings.Contains(entry.Message, "SECRET") {
			t.Fatal("sensitive log")
		}
		for _, field := range entry.Context {
			if strings.Contains(field.String, "SECRET") {
				t.Fatal("sensitive log field")
			}
		}
	}
}

func TestRoomCodeCapacityMetrics(t *testing.T) {
	o, err := New(zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = o.Shutdown(context.Background()) }()
	if err := o.ObserveRoomCodes(func(context.Context) ([]backend.RoomCodeUsage, error) {
		return []backend.RoomCodeUsage{{Length: 6, Fresh: 999990, Active: 3, Cooling: 5, Reusable: 2, Conflicts: 7}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	o.Handler(http.NotFoundHandler()).ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	body := r.Body.String()
	for _, want := range []struct{ name, state, value string }{
		{"mahjong_room_codes", "fresh", "999990"}, {"mahjong_room_codes", "active", "3"}, {"mahjong_room_codes", "cooling", "5"}, {"mahjong_room_codes", "reusable", "2"}, {"mahjong_room_code_conflicts_total", "", "7"},
	} {
		found := false
		for _, line := range strings.Split(body, "\n") {
			if strings.HasPrefix(line, want.name+"{") && strings.Contains(line, `length="6"`) && (want.state == "" || strings.Contains(line, `state="`+want.state+`"`)) && strings.HasSuffix(line, " "+want.value) {
				found = true
			}
		}
		if !found {
			t.Fatal("missing capacity metric", want)
		}
	}

}
