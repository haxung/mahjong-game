package backend

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"
	"time"

	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/sqlite"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
)

// This fixture changes seat count only; Mahjong rules are outside these service tests.
type fourSeatEngine struct{ testengine.Engine }

func (e *fourSeatEngine) Describe() api.Descriptor {
	d := e.Engine.Describe()
	d.MinSeats = 4
	d.MaxSeats = 4
	return d
}
func (e *fourSeatEngine) Normalize(c json.RawMessage) (api.RuleSpec, error) {
	r, err := e.Engine.Normalize(c)
	r.SeatCount = 4
	return r, err
}

func setupDissolution(t *testing.T) (*Host, string, string, *time.Time) {
	t.Helper()
	e := &fourSeatEngine{Engine: testengine.Engine{ID: "dissolution"}}
	h, err := New(&memory.Store{}, e)
	if err != nil {
		t.Fatal(err)
	}
	now := h.now().UTC()
	h.now = func() time.Time { return now }
	out := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: e.ID})
	mustOK(t, out)
	var r Room
	if err = json.Unmarshal(out.Data, &r); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"bob", "carol", "dave"} {
		mustOK(t, command(h, u, "room.join", r.ID))
	}
	for _, u := range []string{"alice", "bob", "carol", "dave"} {
		mustOK(t, command(h, u, "room.ready", r.ID))
	}
	mustOK(t, command(h, "alice", "room.start", r.ID))
	_, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return h, r.ID, d.Rooms[r.ID].SessionID, &now
}
func vote(h *Host, user, rid, sid string) Response {
	return h.Do(ctx, user, Request{Protocol: "v1.0.0", ID: id(), Type: "room.dissolve", RoomID: rid, SessionID: sid})
}
func dissolutionState(t *testing.T, h *Host, rid, sid string, closed bool) *Session {
	t.Helper()
	_, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if (d.Rooms[rid] == nil) != closed {
		t.Fatal("wrong room closure")
	}
	s := d.Sessions[sid]
	if closed && (s.Status != "cancelled" || len(s.Timers) != 0 || len(s.Result) != 0) {
		t.Fatal("wrong cancellation result")
	}
	return s
}
func TestDissolutionMajorityAndIdempotency(t *testing.T) {
	h, rid, sid, _ := setupDissolution(t)
	if out := vote(h, "eve", rid, sid); out.Code != "FORBIDDEN" {
		t.Fatal(out)
	}
	if out := vote(h, "alice", rid, "old"); out.Code != "STALE_SESSION" {
		t.Fatal(out)
	}
	mustOK(t, vote(h, "alice", rid, sid))
	mustOK(t, vote(h, "alice", rid, sid))
	mustOK(t, vote(h, "bob", rid, sid))
	dissolutionState(t, h, rid, sid, false)
	q := Request{Protocol: "v1.0.0", ID: id(), Type: "room.dissolve", RoomID: rid, SessionID: sid}
	out := h.Do(ctx, "carol", q)
	mustOK(t, out)
	if !reflect.DeepEqual(out, h.Do(ctx, "carol", q)) {
		t.Fatal("closing retry not idempotent")
	}
	s := dissolutionState(t, h, rid, sid, true)
	if len(s.ServiceEvents) != 1 || len(s.ServiceEvents[0].Dissolution.Voters) != 3 {
		t.Fatal("vote evidence missing")
	}
	if _, err := h.Audit(ctx, "alice", sid, nil); err != nil {
		t.Fatal(err)
	}
	mustOK(t, h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "dissolution"}))
}
func TestDissolutionOfflineThresholds(t *testing.T) {
	for _, online := range []int{1, 2, 3, 4} {
		t.Run(string(rune('0'+online)), func(t *testing.T) {
			h, rid, sid, now := setupDissolution(t)
			*now = now.Add(OfflineGrace)
			users := []string{"alice", "bob", "carol", "dave"}
			for _, u := range users[:online] {
				h.TouchPresence(u)
			}
			mustOK(t, vote(h, "alice", rid, sid))
			if online <= 2 {
				dissolutionState(t, h, rid, sid, true)
				return
			}
			dissolutionState(t, h, rid, sid, false)
			mustOK(t, vote(h, "bob", rid, sid))
			dissolutionState(t, h, rid, sid, online == 3)
			if online == 4 {
				mustOK(t, vote(h, "carol", rid, sid))
				dissolutionState(t, h, rid, sid, true)
			}
		})
	}
}
func TestDissolutionGraceAndReconnect(t *testing.T) {
	h, rid, sid, now := setupDissolution(t)
	*now = now.Add(OfflineGrace - time.Nanosecond)
	h.TouchPresence("alice")
	h.TouchPresence("bob")
	mustOK(t, vote(h, "alice", rid, sid))
	dissolutionState(t, h, rid, sid, false)
	*now = now.Add(time.Nanosecond)
	// The changed electorate replaces the old ballot; the caller still supplies a fresh vote.
	mustOK(t, vote(h, "bob", rid, sid))
	dissolutionState(t, h, rid, sid, true)
	h, rid, sid, now = setupDissolution(t)
	*now = now.Add(OfflineGrace)
	h.TouchPresence("alice")
	h.TouchPresence("bob")
	h.TouchPresence("carol")
	mustOK(t, vote(h, "alice", rid, sid))
	h.TouchPresence("dave")
	snap, err := h.Snapshot(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Rooms[0].Dissolution != nil || len(snap.Rooms[0].Votes) != 0 {
		t.Fatal("obsolete votes displayed")
	}
	mustOK(t, vote(h, "bob", rid, sid))
	mustOK(t, vote(h, "carol", rid, sid))
	dissolutionState(t, h, rid, sid, false)
	mustOK(t, vote(h, "dave", rid, sid))
	dissolutionState(t, h, rid, sid, true)
}
func TestTwoPlayerDissolutionRequiresBoth(t *testing.T) {
	h, rid, sid := setup(t, &testengine.Engine{ID: "two"}, &memory.Store{})
	now := h.now().UTC().Add(OfflineGrace)
	h.now = func() time.Time { return now }
	h.TouchPresence("alice")
	h.TouchPresence("bob")
	mustOK(t, vote(h, "alice", rid, sid))
	dissolutionState(t, h, rid, sid, false)
	mustOK(t, vote(h, "bob", rid, sid))
	dissolutionState(t, h, rid, sid, true)
}
func TestDissolutionPreservesCompletedHistoryAndLedger(t *testing.T) {
	store, err := sqlite.Open(ctx, t.TempDir()+"/dissolution.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	e := &testengine.Engine{ID: "records"}
	h, rid, first := setup(t, e, store)
	finishSynthetic(t, h, rid, first)
	continueAll(t, h, rid, first)
	_, before, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	completed := jsonBytes(before.Sessions[first])
	for _, u := range []string{"alice", "bob"} {
		mustOK(t, command(h, u, "room.ready", rid))
	}
	mustOK(t, command(h, "alice", "room.start", rid))
	_, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sid := d.Rooms[rid].SessionID
	mustOK(t, action(h, "alice", rid, sid, "d0", id()))
	_, d, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	accounts := jsonBytes(d.Sessions[sid].Accounts)
	history := jsonBytes(d.Sessions[sid].History)
	mustOK(t, vote(h, "alice", rid, sid))
	mustOK(t, vote(h, "bob", rid, sid))
	restored, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	if err = restored.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, err = restored.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if string(completed) != string(jsonBytes(d.Sessions[first])) || string(accounts) != string(jsonBytes(d.Sessions[sid].Accounts)) || string(history) != string(jsonBytes(d.Sessions[sid].History)) {
		t.Fatal("dissolution changed prior results or committed ledger")
	}
	records, err := restored.Records(ctx, "alice")
	if err != nil || len(records) != 2 {
		t.Fatal(records, err)
	}
	if _, err = restored.Replay(ctx, "alice", sid, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = restored.Verification(ctx, "alice", sid); code(err) != "VERIFICATION_NOT_AVAILABLE" {
		t.Fatal(err)
	}
}
func TestDissolutionConcurrentVotes(t *testing.T) {
	h, rid, sid, _ := setupDissolution(t)
	var wg sync.WaitGroup
	for _, u := range []string{"alice", "bob", "carol"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := vote(h, u, rid, sid)
			if out.Code != "OK" {
				t.Error(out)
			}
		}()
	}
	wg.Wait()
	dissolutionState(t, h, rid, sid, true)
}

func TestDissolutionRestartInvalidatesBallot(t *testing.T) {
	h, rid, sid, _ := setupDissolution(t)
	mustOK(t, vote(h, "alice", rid, sid))
	restored, err := New(h.store, &fourSeatEngine{Engine: testengine.Engine{ID: "dissolution"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = restored.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	snap, err := restored.Snapshot(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Rooms[0].Dissolution != nil {
		t.Fatal("old presence epoch kept its votes")
	}
	mustOK(t, vote(restored, "bob", rid, sid))
	mustOK(t, vote(restored, "carol", rid, sid))
	dissolutionState(t, restored, rid, sid, false)
	mustOK(t, vote(restored, "dave", rid, sid))
	dissolutionState(t, restored, rid, sid, true)
}

func TestMatchedRoomDissolution(t *testing.T) {
	h, err := New(&memory.Store{}, &testengine.Engine{ID: "matched"})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"alice", "bob"} {
		mustOK(t, h.Do(ctx, u, Request{Protocol: "v1.0.0", ID: id(), Type: "match.join", Engine: "matched"}))
	}
	for _, u := range []string{"alice", "bob"} {
		mustOK(t, command(h, u, "match.confirm", ""))
	}
	snap, err := h.Snapshot(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	r := snap.Rooms[0]
	if r.Kind != RoomMatch {
		t.Fatal("expected matching room")
	}
	mustOK(t, command(h, "alice", "room.ready", r.ID))
	mustOK(t, command(h, "bob", "room.ready", r.ID))
	snap, err = h.Snapshot(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	r = snap.Rooms[0]
	mustOK(t, vote(h, "alice", r.ID, r.SessionID))
	dissolutionState(t, h, r.ID, r.SessionID, false)
	mustOK(t, vote(h, "bob", r.ID, r.SessionID))
	dissolutionState(t, h, r.ID, r.SessionID, true)
}

func TestDissolutionAtomicFailureAndLostAcknowledgement(t *testing.T) {
	store := &failingStore{}
	h, rid, sid := setup(t, &testengine.Engine{ID: "atomic-dissolution"}, store)
	mustOK(t, vote(h, "alice", rid, sid))
	q := Request{Protocol: "v1.0.0", ID: id(), Type: "room.dissolve", RoomID: rid, SessionID: sid}
	store.fail = true
	if out := h.Do(ctx, "bob", q); out.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(out)
	}
	s := dissolutionState(t, h, rid, sid, false)
	if s.Status != "running" || len(s.ServiceEvents) != 0 {
		t.Fatal("partial cancellation committed")
	}
	store.fail = false
	store.uncertain = true
	if out := h.Do(ctx, "bob", q); out.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(out)
	}
	store.uncertain = false
	mustOK(t, h.Do(ctx, "bob", q))
	s = dissolutionState(t, h, rid, sid, true)
	if len(s.ServiceEvents) != 1 {
		t.Fatal("retry duplicated cancellation")
	}
}

func TestDissolutionRejectsInvalidEvidence(t *testing.T) {
	h, rid, sid, _ := setupDissolution(t)
	for _, u := range []string{"alice", "bob", "carol"} {
		mustOK(t, vote(h, u, rid, sid))
	}
	s := dissolutionState(t, h, rid, sid, true)
	s.ServiceEvents[0].Dissolution.Voters = []string{"alice", "alice", "alice"}
	if err := validateServiceEvents(s, false); code(err) != "CORRUPT_STATE" {
		t.Fatal("duplicate votes accepted", err)
	}
}

func TestDissolutionVotesDoNotExpire(t *testing.T) {
	h, rid, sid, now := setupDissolution(t)
	mustOK(t, vote(h, "alice", rid, sid))
	for range 4 {
		*now = now.Add(4 * time.Minute)
		for _, user := range []string{"alice", "bob", "carol", "dave"} {
			h.TouchPresence(user)
		}
	}
	snap, err := h.Snapshot(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Rooms[0].Votes["alice"] {
		t.Fatal("vote expired")
	}
	mustOK(t, vote(h, "bob", rid, sid))
	dissolutionState(t, h, rid, sid, false)
	mustOK(t, vote(h, "carol", rid, sid))
	dissolutionState(t, h, rid, sid, true)
}

func TestAllOfflineUsesLastActivityAndStrictBoundary(t *testing.T) {
	h, rid, sid, now := setupDissolution(t)
	*now = now.Add(2 * time.Minute)
	h.TouchPresence("carol")
	*now = now.Add(2 * time.Minute)
	h.TouchPresence("dave")
	*now = now.Add(time.Minute)
	if closed, err := h.closeOfflineRoom(ctx, rid); err != nil || closed {
		t.Fatal("closed before last member's grace", err)
	}
	*now = now.Add(4 * time.Minute)
	if closed, err := h.closeOfflineRoom(ctx, rid); err != nil || closed {
		t.Fatal("closed at exactly five minutes", err)
	}
	before := dissolutionState(t, h, rid, sid, false)
	*now = now.Add(time.Nanosecond)
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	after := dissolutionState(t, h, rid, sid, true)
	if after.ServiceEvents[len(after.ServiceEvents)-1].Reason != "all_offline" || !reflect.DeepEqual(before.Accounts, after.Accounts) || !reflect.DeepEqual(before.History, after.History) {
		t.Fatal("automatic closure changed game history")
	}
	if _, err := h.Audit(ctx, "alice", sid, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAllOfflineActivityRestartsCountdown(t *testing.T) {
	h, rid, sid, now := setupDissolution(t)
	*now = now.Add(OfflineGrace - time.Second)
	h.TouchPresence("bob")
	*now = now.Add(2 * time.Second)
	if closed, err := h.closeOfflineRoom(ctx, rid); err != nil || closed {
		t.Fatal("ignored returning player", err)
	}
	*now = now.Add(OfflineGrace)
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	dissolutionState(t, h, rid, sid, true)
}

func TestAllOfflineWaitingRoomAndAtomicRetry(t *testing.T) {
	store := &failingStore{}
	h, err := New(store, &testengine.Engine{ID: "idle"})
	if err != nil {
		t.Fatal(err)
	}
	now := h.now().UTC()
	h.now = func() time.Time { return now }
	out := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "idle"})
	mustOK(t, out)
	var room Room
	if err = json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	now = now.Add(OfflineGrace + time.Nanosecond)
	store.fail = true
	if err = h.Tick(ctx); err == nil {
		t.Fatal("missing storage failure")
	}
	_, d, err := h.load(ctx)
	if err != nil || d.Rooms[room.ID] == nil {
		t.Fatal("partial waiting-room cleanup", err)
	}
	store.fail = false
	if err = h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, err = h.load(ctx)
	if err != nil || d.Rooms[room.ID] != nil || len(d.Sessions) != 0 {
		t.Fatal("waiting room not closed or fabricated session", err)
	}
	mustOK(t, h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "idle"}))
}

func TestAllOfflinePausedAndRestartGrace(t *testing.T) {
	h, rid, sid, _ := setupDissolution(t)
	base, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d.Sessions[sid].service("paused", "test")
	if err = h.save(ctx, base, d); err != nil {
		t.Fatal(err)
	}
	restored, err := New(h.store, &fourSeatEngine{Engine: testengine.Engine{ID: "dissolution"}})
	if err != nil {
		t.Fatal(err)
	}
	now := restored.presence.started
	restored.now = func() time.Time { return now }
	now = now.Add(OfflineGrace)
	if closed, err := restored.closeOfflineRoom(ctx, rid); err != nil || closed {
		t.Fatal("restart grace not respected", err)
	}
	now = now.Add(time.Nanosecond)
	if err = restored.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	dissolutionState(t, restored, rid, sid, true)
	if err = restored.Recover(ctx); err != nil {
		t.Fatal(err)
	}
}
