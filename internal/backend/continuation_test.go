package backend

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/sqlite"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
)

type continuationEngine struct{ *testengine.Engine }

func (e continuationEngine) Start(r api.StartRequest) (api.Transition, error) {
	t, err := e.Engine.Start(r)
	if err == nil {
		t.Runtime = api.Runtime{Continue: &api.Continuation{ID: "c0", DeadlineClass: "settlement"}}
	}
	return t, err
}
func continueAll(t *testing.T, h *Host, rid, sid string) {
	t.Helper()
	snap, err := h.Snapshot(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var room *Room
	for _, r := range snap.Rooms {
		if r.ID == rid {
			room = r
		}
	}
	if room == nil || room.Continuation == nil {
		t.Fatal("missing continuation")
	}
	for _, m := range room.Members {
		if m.Bot == "" {
			mustOK(t, h.Do(ctx, m.User, Request{Protocol: "v1.0.0", ID: id(), Type: "game.continue", RoomID: rid, SessionID: sid, ContinuationID: room.Continuation.ID}))
		}
	}
}
func TestContinuationAcknowledgementsAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "continue.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	e := continuationEngine{&testengine.Engine{ID: "continuation"}}
	h, rid, sid := setup(t, e, store)
	now := h.now().UTC()
	h.now = func() time.Time { return now }
	_, initial, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	deadline := initial.Rooms[rid].Continuation.Deadline
	before := jsonBytes(initial.Sessions[sid])
	q := Request{Protocol: "v1.0.0", ID: "alice-continue", Type: "game.continue", RoomID: rid, SessionID: sid, ContinuationID: "c0"}
	mustOK(t, h.Do(ctx, "alice", q))
	mustOK(t, h.Do(ctx, "alice", q))
	now = now.Add(4 * time.Second)
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, waiting, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, jsonBytes(waiting.Sessions[sid])) {
		t.Fatal("one acknowledgement advanced engine or changed settlement")
	}
	if !waiting.Rooms[rid].Continuation.Deadline.Equal(deadline) {
		t.Fatal("deadline reset")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	restored, err := New(reopened, e)
	if err != nil {
		t.Fatal(err)
	}
	restored.now = func() time.Time { return now }
	if err := restored.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	snap, err := restored.Snapshot(ctx, "alice")
	if err != nil || !snap.Rooms[0].Continuation.Confirmed["alice"] || !snap.Rooms[0].Continuation.Deadline.Equal(deadline) {
		t.Fatal("confirmation not restored", err)
	}
	bob := q
	bob.ID = "bob-continue"
	mustOK(t, restored.Do(ctx, "bob", bob))
	mustOK(t, restored.Do(ctx, "bob", bob))
	mustOK(t, restored.Do(ctx, "alice", q))
	_, after, err := restored.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Sessions[sid].Revision != initial.Sessions[sid].Revision+1 || after.Sessions[sid].Accounts["0"].Balance != 90 || after.Rooms[rid].Continuation != nil {
		t.Fatal("continuation did not advance exactly once")
	}
	if _, err := restored.Audit(ctx, "alice", sid, nil); err != nil {
		t.Fatal(err)
	}
	bob.ID = "stale"
	if got := restored.Do(ctx, "bob", bob); got.Code != "STALE_CONTINUATION" {
		t.Fatal(got)
	}
}
func TestContinuationRejectsWrongTargetsAndExpires(t *testing.T) {
	h, rid, sid := setup(t, continuationEngine{&testengine.Engine{ID: "continue-timeout"}}, &memory.Store{})
	q := Request{Protocol: "v1.0.0", ID: id(), Type: "game.continue", RoomID: rid, SessionID: sid, ContinuationID: "c0"}
	tests := []struct{ user, session, continuation, code string }{
		{"eve", sid, "c0", "FORBIDDEN"}, {"alice", "old", "c0", "STALE_SESSION"}, {"alice", sid, "old", "STALE_CONTINUATION"}, {"alice", sid, "", "INVALID_PARAMETERS"},
	}
	_, d, _ := h.load(ctx)
	before := jsonBytes(d.Sessions[sid])
	for _, tc := range tests {
		req := q
		req.ID = id()
		req.SessionID = tc.session
		req.ContinuationID = tc.continuation
		if got := h.Do(ctx, tc.user, req); got.Code != tc.code {
			t.Fatal(got)
		}
	}
	_, d, _ = h.load(ctx)
	if string(before) != string(jsonBytes(d.Sessions[sid])) {
		t.Fatal("rejected acknowledgement changed engine")
	}
	deadline := d.Rooms[rid].Continuation.Deadline
	h.now = func() time.Time { return deadline }
	if got := h.Do(ctx, "alice", q); got.Code != "DEADLINE_EXCEEDED" {
		t.Fatal(got)
	}
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, _ = h.load(ctx)
	if d.Sessions[sid].Revision != 2 || d.Rooms[rid].Continuation != nil {
		t.Fatal("timeout did not release continuation")
	}
}
func TestFinalResultsWaitForAllPlayers(t *testing.T) {
	h, rid, sid := setup(t, &testengine.Engine{ID: "final-result"}, &memory.Store{})
	mustOK(t, action(h, "alice", rid, sid, "d0", id()))
	mustOK(t, action(h, "bob", rid, sid, "d1", id()))
	snap, err := h.Snapshot(ctx, "alice")
	if err != nil || len(snap.Views) != 1 || snap.Views[0].Status != "ended" || snap.Rooms[0].Status != "running" {
		t.Fatal("final result disappeared before acknowledgement", err)
	}
	_, d, _ := h.load(ctx)
	before := jsonBytes(d.Sessions[sid])
	continueAll(t, h, rid, sid)
	_, d, _ = h.load(ctx)
	if d.Rooms[rid].Status != "waiting" || d.Rooms[rid].SessionID != "" || d.Rooms[rid].Continuation != nil || string(before) != string(jsonBytes(d.Sessions[sid])) {
		t.Fatal("final acknowledgement changed ledger or did not release room")
	}
	mustOK(t, seatCommand(h, "alice", rid, "1", "bob"))
}
func TestContinuationConcurrencyAndLostConfirmation(t *testing.T) {
	store := &failingStore{}
	h, rid, sid := setup(t, continuationEngine{&testengine.Engine{ID: "concurrent-continue"}}, store)
	request := func(user string) Request {
		return Request{Protocol: "v1.0.0", ID: user, Type: "game.continue", RoomID: rid, SessionID: sid, ContinuationID: "c0"}
	}
	store.fail = true
	if got := h.Do(ctx, "alice", request("alice")); got.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(got)
	}
	store.fail = false
	_, d, _ := h.load(ctx)
	if d.Rooms[rid].Continuation.Confirmed["alice"] {
		t.Fatal("failed write kept confirmation")
	}
	store.uncertain = true
	if got := h.Do(ctx, "alice", request("alice")); got.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(got)
	}
	store.uncertain = false
	mustOK(t, h.Do(ctx, "alice", request("alice")))
	var wg sync.WaitGroup
	results := make(chan Response, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- h.Do(ctx, "bob", request("bob")) }()
	}
	wg.Wait()
	close(results)
	for result := range results {
		mustOK(t, result)
	}
	_, d, _ = h.load(ctx)
	if d.Sessions[sid].Revision != 2 || d.Sessions[sid].Accounts["0"].Balance != 90 {
		t.Fatal("duplicate continuation")
	}
}

type continuationBot struct{}

func (continuationBot) ID() string { return "continue-test-bot" }
func (continuationBot) Choose(_ context.Context, _ api.SeatID, observation api.Observation) (api.ActionOption, error) {
	return observation.Actions[0], nil
}
func TestFinalResultTimeoutAndBotExclusion(t *testing.T) {
	e := &testengine.Engine{ID: "bot-final"}
	registry, err := NewRegistry([]api.Engine{e})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewWithRegistry(ctx, &memory.Store{}, registry, WithBotPolicy(e.ID, continuationBot{}))
	if err != nil {
		t.Fatal(err)
	}
	count := 1
	created := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: e.ID, BotCount: &count})
	mustOK(t, created)
	var room Room
	if err := json.Unmarshal(created.Data, &room); err != nil {
		t.Fatal(err)
	}
	rid := room.ID
	mustOK(t, command(h, "alice", "room.ready", rid))
	mustOK(t, command(h, "alice", "room.start", rid))
	_, d, _ := h.load(ctx)
	sid := d.Rooms[rid].SessionID
	mustOK(t, action(h, "alice", rid, sid, "d0", id()))
	bot := d.Rooms[rid].Members[1].User
	mustOK(t, h.execute(ctx, bot, Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: rid, SessionID: sid, DecisionID: "d1", ActionID: "take"}))
	q := Request{Protocol: "v1.0.0", ID: id(), Type: "game.continue", RoomID: rid, SessionID: sid, ContinuationID: completionID(d.Sessions[sid])}
	mustOK(t, h.Do(ctx, "alice", q))
	_, d, _ = h.load(ctx)
	if d.Rooms[rid].Status != "waiting" {
		t.Fatal("bot blocked continuation")
	}

	h2, rid2, sid2 := setup(t, &testengine.Engine{ID: "timeout-final"}, &memory.Store{})
	mustOK(t, action(h2, "alice", rid2, sid2, "d0", id()))
	mustOK(t, action(h2, "bob", rid2, sid2, "d1", id()))
	_, d, _ = h2.load(ctx)
	deadline := d.Rooms[rid2].Continuation.Deadline
	h2.now = func() time.Time { return deadline }
	if err := h2.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, _ = h2.load(ctx)
	if d.Rooms[rid2].Status != "waiting" || d.Sessions[sid2].Status != "ended" {
		t.Fatal("final timeout lost completion")
	}
}

func TestMatchedFinalResultsReleaseClaimsAfterConfirmation(t *testing.T) {
	e := &testengine.Engine{ID: "matched-final"}
	h, err := New(&memory.Store{}, e)
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "bob"} {
		mustOK(t, h.Do(ctx, user, Request{Protocol: "v1.0.0", ID: id(), Type: "match.join", Engine: e.ID}))
	}
	mustOK(t, command(h, "alice", "match.confirm", ""))
	result := command(h, "bob", "match.confirm", "")
	mustOK(t, result)
	var room Room
	if err := json.Unmarshal(result.Data, &room); err != nil {
		t.Fatal(err)
	}
	if room.Kind != RoomMatch || room.JoinCode != "" {
		t.Fatal("matching allocated short code", room)
	}
	mustOK(t, command(h, "alice", "room.ready", room.ID))
	result = command(h, "bob", "room.ready", room.ID)
	mustOK(t, result)
	if err := json.Unmarshal(result.Data, &room); err != nil {
		t.Fatal(err)
	}
	rid, sid := room.ID, room.SessionID
	mustOK(t, action(h, "alice", rid, sid, "d0", id()))
	mustOK(t, action(h, "bob", rid, sid, "d1", id()))
	if got := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "match.join", Engine: e.ID}); got.Code != "ALREADY_OCCUPIED" {
		t.Fatal(got)
	}
	continueAll(t, h, rid, sid)
	_, d, err := h.load(ctx)
	if err != nil || d.Rooms[rid] != nil || d.Sessions[sid].Status != "ended" || occupied(d, "alice") || occupied(d, "bob") {
		t.Fatal("matching claims or final results not preserved", err)
	}
	mustOK(t, h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "match.join", Engine: e.ID}))
}
