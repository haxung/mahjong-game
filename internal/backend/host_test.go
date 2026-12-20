package backend

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
)

var ctx = context.Background()

func command(h *Host, user, kind, rid string) Response {
	q := Request{Protocol: "v1.0.0", ID: id(), Type: kind, RoomID: rid}
	if kind == "room.join" || kind == "match.cancel" || kind == "match.confirm" || kind == "room.dissolve" {
		_, d, err := h.load(ctx)
		if err != nil {
			panic(err)
		}
		if t := d.Tickets[user]; t != nil {
			q.TicketID = t.ID
			q.ReservationID = t.Reservation
		}
		if r := d.Rooms[rid]; r != nil {
			q.SessionID = r.SessionID
			if kind == "room.join" {
				q.SessionID = ""
				q.JoinCode = r.JoinCode
			}
		}
	}
	return h.Do(ctx, user, q)
}
func setup(t *testing.T, e api.Engine, store storage.Store) (*Host, string, string) {
	t.Helper()
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	out := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: e.Describe().EngineID})
	mustOK(t, out)
	var r Room
	if err := json.Unmarshal(out.Data, &r); err != nil {
		t.Fatal(err)
	}
	mustOK(t, command(h, "bob", "room.join", r.ID))
	mustOK(t, command(h, "alice", "room.ready", r.ID))
	mustOK(t, command(h, "bob", "room.ready", r.ID))
	mustOK(t, command(h, "alice", "room.start", r.ID))
	_, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return h, r.ID, d.Rooms[r.ID].SessionID
}
func mustOK(t *testing.T, r Response) {
	t.Helper()
	if r.Code != "OK" {
		t.Fatalf("response: %+v", r)
	}
}
func action(h *Host, user, rid, sid, decision, request string) Response {
	return h.Do(ctx, user, Request{Protocol: "v1.0.0", ID: request, Type: "game.action", RoomID: rid, SessionID: sid, DecisionID: decision, ActionID: "take"})
}
func TestHostEngineInterchangeAndReplay(t *testing.T) {
	for _, e := range []*testengine.Engine{{ID: "a", Dealer: "0"}, {ID: "b", Dealer: "1"}} {
		t.Run(e.ID, func(t *testing.T) {
			store := &memory.Store{}
			h, rid, sid := setup(t, e, store)
			mustOK(t, action(h, "alice", rid, sid, "d0", "first"))
			_, d, _ := h.load(ctx)
			s := d.Sessions[sid]
			if s.Accounts["0"].Balance != 90 || s.Accounts["1"].Balance != 110 || s.Progress.Dealer != e.Dealer {
				t.Fatal("host changed rule result")
			}
			h2, err := New(store, e)
			if err != nil {
				t.Fatal(err)
			}
			mustOK(t, action(h2, "bob", rid, sid, "d1", "second"))
			continueAll(t, h2, rid, sid)
			_, d, _ = h2.load(ctx)
			if d.Sessions[sid].Status != "ended" || d.Rooms[rid].Status != "waiting" {
				t.Fatal("end not applied")
			}
			v, err := h2.Replay(ctx, "alice", sid, 1)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(v.Observation.Public), `"step":1`) {
				t.Fatal("wrong replay step")
			}
			b, _ := json.Marshal(v)
			if strings.Contains(string(b), "never-broadcast") {
				t.Fatal("secret leaked")
			}
			if _, err = h2.Replay(ctx, "eve", sid, 0); code(err) != "FORBIDDEN" {
				t.Fatal("unauthorized replay")
			}
			if _, err = h2.Replay(ctx, "alice", sid, 99); code(err) != "INVALID_PARAMETERS" {
				t.Fatal("bad step")
			}
		})
	}
}
func TestIdempotencyAndDeadline(t *testing.T) {
	h, rid, sid := setup(t, &testengine.Engine{ID: "a"}, &memory.Store{})
	mustOK(t, action(h, "alice", rid, sid, "d0", "once"))
	mustOK(t, action(h, "alice", rid, sid, "d0", "once"))
	q := Request{Protocol: "v1.0.0", ID: "once", Type: "room.leave", RoomID: rid}
	if r := h.Do(ctx, "alice", q); r.Code != "REQUEST_CONFLICT" {
		t.Fatal(r)
	}
	_, d, _ := h.load(ctx)
	if d.Sessions[sid].Accounts["0"].Balance != 90 {
		t.Fatal("double charged")
	}
	deadline := d.Sessions[sid].Timers[0].Deadline
	h.now = func() time.Time { return deadline }
	if r := action(h, "bob", rid, sid, "d1", "late"); r.Code != "DEADLINE_EXCEEDED" {
		t.Fatal(r)
	}
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, _ = h.load(ctx)
	if d.Sessions[sid].Status != "ended" {
		t.Fatal("timeout did not reach engine")
	}
}
func TestBadEngineRollsBackAndPauses(t *testing.T) {
	for _, e := range []*testengine.Engine{{ID: "a", BadLedger: true}, {ID: "a", Crash: true}} {
		h, rid, sid := setup(t, e, &memory.Store{})
		r := action(h, "alice", rid, sid, "d0", "bad")
		if r.Code != "ENGINE_INVARIANT_BROKEN" {
			t.Fatal(r)
		}
		_, d, _ := h.load(ctx)
		s := d.Sessions[sid]
		if _, err := h.Review(ctx, "alice", sid, sid+"/hand/1", "all", 0, 1); code(err) != "REPLAY_NOT_AVAILABLE" {
			t.Fatal("paused full review", err)
		}
		if s.Revision != 1 || s.Accounts["0"].Balance != 100 || s.Batches["immediate"] || s.Status != "paused" {
			t.Fatalf("partial commit: %+v", s)
		}
	}
}

type failingStore struct {
	memory.Store
	fail      bool
	uncertain bool
}

func (s *failingStore) Commit(ctx context.Context, changes storage.Transaction) error {
	if s.fail {
		return errors.New("injected")
	}
	err := s.Store.Commit(ctx, changes)
	if s.uncertain {
		return errors.New("lost ack")
	}
	return err
}
func TestPersistenceFailureAndLostAck(t *testing.T) {
	store := &failingStore{}
	h, rid, sid := setup(t, &testengine.Engine{ID: "a"}, store)
	store.fail = true
	if r := action(h, "alice", rid, sid, "d0", "retry"); r.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(r)
	}
	store.fail = false
	store.uncertain = true
	if r := action(h, "alice", rid, sid, "d0", "retry"); r.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(r)
	}
	store.uncertain = false
	mustOK(t, action(h, "alice", rid, sid, "d0", "retry"))
	_, d, _ := h.load(ctx)
	if d.Sessions[sid].Revision != 2 || d.Sessions[sid].Accounts["0"].Balance != 90 {
		t.Fatal("retry duplicated transition")
	}
}
func TestConcurrentOccupancy(t *testing.T) {
	h, _ := New(&memory.Store{}, &testengine.Engine{ID: "a"})
	var wg sync.WaitGroup
	success := make(chan bool, 20)
	for range 20 {
		wg.Go(func() {
			r := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "a"})
			success <- r.Code == "OK"
		})
	}
	wg.Wait()
	close(success)
	n := 0
	for ok := range success {
		if ok {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("created %d rooms", n)
	}
}
func TestMatchConfirmationAndExpiry(t *testing.T) {
	h, _ := New(&memory.Store{}, &testengine.Engine{ID: "a"})
	join := func(u string) {
		mustOK(t, h.Do(ctx, u, Request{Protocol: "v1.0.0", ID: id(), Type: "match.join", Engine: "a"}))
	}
	join("alice")
	join("bob")
	mustOK(t, command(h, "alice", "match.confirm", ""))
	_, d, _ := h.load(ctx)
	deadline := d.Reservations[d.Tickets["alice"].Reservation].Deadline
	h.now = func() time.Time { return deadline }
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, _ = h.load(ctx)
	if d.Tickets["bob"] != nil || d.Tickets["alice"] == nil || d.Tickets["alice"].Reservation != "" {
		t.Fatal("reservation leak")
	}
	join("carol")
	mustOK(t, command(h, "alice", "match.confirm", ""))
	result := command(h, "carol", "match.confirm", "")
	mustOK(t, result)
	var room Room
	if err := json.Unmarshal(result.Data, &room); err != nil {
		t.Fatal(err)
	}
	mustOK(t, command(h, "alice", "room.ready", room.ID))
	mustOK(t, command(h, "carol", "room.ready", room.ID))
	_, d, _ = h.load(ctx)
	if len(d.Tickets) != 0 || len(d.Sessions) != 1 {
		t.Fatal("match not assigned")
	}
}
func TestEntropyAndVersionBinding(t *testing.T) {
	store := &memory.Store{}
	h, rid, sid := setup(t, &testengine.Engine{ID: "a", Entropy: true}, store)
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, _ := h.load(ctx)
	s := d.Sessions[sid]
	if !s.SeenEntropy["seed"] || len(s.History[1].Input.Entropy.Material) != 32 {
		t.Fatal("entropy not committed")
	}
	other, _ := New(store, &testengine.Engine{ID: "b"})
	if _, err := other.Snapshot(ctx, "alice"); code(err) != "VERSION_UNSUPPORTED" {
		t.Fatal(err)
	}
	if r := action(other, "alice", rid, sid, "d1", "unavailable"); r.Code != "VERSION_UNSUPPORTED" {
		t.Fatal(r)
	}
}
func TestScheduleKeepsDeadline(t *testing.T) {
	s := &Session{Members: []Member{{Seat: "0"}}, SeenDecisions: map[string]bool{}, SeenContinue: map[string]bool{}, SeenEntropy: map[string]bool{}}
	r := api.Runtime{Decisions: []api.Decision{{ID: "d", Actors: []api.SeatID{"0"}, DeadlineClass: "response"}}}
	now := time.Now()
	ts, err := schedule(s, r, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	s.Timers = ts
	next, err := schedule(s, r, 2, now.Add(time.Second))
	if err != nil || !next[0].Deadline.Equal(ts[0].Deadline) || next[0].Generation != 1 {
		t.Fatal("deadline reset")
	}
	s.Timers = nil
	if _, err := schedule(s, r, 3, now); err == nil {
		t.Fatal("reused decision")
	}
}
func TestArithmeticAndCAS(t *testing.T) {
	if _, ok := checkedAdd(math.MaxInt64, 1); ok {
		t.Fatal("overflow")
	}
	if _, ok := checkedAdd(math.MinInt64, -1); ok {
		t.Fatal("underflow")
	}
	store := &memory.Store{}
	if err := store.Commit(ctx, storage.Transaction{Claims: []storage.Change[storage.Claim]{{ID: "key", Value: &storage.Claim{}}}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Commit(ctx, storage.Transaction{Claims: []storage.Change[storage.Claim]{{ID: "key", Value: &storage.Claim{}}}}); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("missing CAS")
	}
}

func TestRecoveryValidatesPinnedState(t *testing.T) {
	store := &memory.Store{}
	h, _, sid := setup(t, &testengine.Engine{ID: "a"}, store)
	recovered, err := New(store, &testengine.Engine{ID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if err = recovered.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	revision, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d.Sessions[sid].Blob.Data = []byte(`{"forged":true}`)
	if err = h.save(ctx, revision, d); err != nil {
		t.Fatal(err)
	}
	if err = recovered.Recover(ctx); code(err) != "CORRUPT_STATE" {
		t.Fatalf("corruption not detected: %v", err)
	}
}

func TestTurnAllowancePreservesExistingDeadline(t *testing.T) {
	s := &Session{Members: []Member{{Seat: "0"}}, SeenDecisions: map[string]bool{}, SeenContinue: map[string]bool{}, SeenEntropy: map[string]bool{}}
	now := time.Now()
	r := api.Runtime{Decisions: []api.Decision{{ID: "turn-allowance", Actors: []api.SeatID{"0"}, DeadlineClass: "turn"}}}
	timers, err := schedule(s, r, 1, now)
	if err != nil || len(timers) != 1 || !timers[0].Deadline.Equal(now.Add(25*time.Second)) {
		t.Fatal("turn must allow 20+5 seconds", timers, err)
	}
	timers[0].Deadline = now.Add(20 * time.Second)
	s.Timers = timers
	next, err := schedule(s, r, 2, now.Add(time.Second))
	if err != nil || !next[0].Deadline.Equal(timers[0].Deadline) {
		t.Fatal("existing deadline changed", err)
	}
}
