package backend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
)

func roomFor(t *testing.T, h *Host, engine string, users ...string) (string, string) {
	t.Helper()
	out := h.Do(ctx, users[0], Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: engine})
	mustOK(t, out)
	var room Room
	if err := json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	for _, u := range users[1:] {
		mustOK(t, command(h, u, "room.join", room.ID))
	}
	for _, u := range users {
		mustOK(t, command(h, u, "room.ready", room.ID))
	}
	mustOK(t, command(h, users[0], "room.start", room.ID))
	_, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return room.ID, d.Rooms[room.ID].SessionID
}

type stalledEngine struct {
	api.Engine
	session string
	entered chan struct{}
	resume  chan struct{}
	once    sync.Once
}

func (e *stalledEngine) Handle(state api.State, in api.Input) (api.Transition, error) {
	blob, err := e.Encode(state)
	if err != nil {
		return api.Transition{}, err
	}
	var value struct {
		Hand string `json:"hand_id"`
	}
	if err = json.Unmarshal(blob.Data, &value); err != nil {
		return api.Transition{}, err
	}
	if in.Kind == "player_action" && strings.HasPrefix(value.Hand, e.session+"/") {
		e.once.Do(func() { close(e.entered) })
		<-e.resume
	}
	return e.Engine.Handle(state, in)
}
func TestBlockedRoomDoesNotBlockOtherRoom(t *testing.T) {
	e := &stalledEngine{Engine: &testengine.Engine{ID: "isolation"}, entered: make(chan struct{}), resume: make(chan struct{})}
	h, err := New(&memory.Store{}, e)
	if err != nil {
		t.Fatal(err)
	}
	a, as := roomFor(t, h, "isolation", "a", "b")
	b, bs := roomFor(t, h, "isolation", "c", "d")
	e.session = as
	done := make(chan Response, 1)
	go func() { done <- action(h, "a", a, as, "d0", "blocked") }()
	select {
	case <-e.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("engine did not block")
	}
	t.Cleanup(func() {
		select {
		case <-e.resume:
		default:
			close(e.resume)
		}
	})
	other := make(chan Response, 1)
	go func() { other <- action(h, "c", b, bs, "d0", "independent") }()
	select {
	case out := <-other:
		mustOK(t, out)
	case <-time.After(3 * time.Second):
		t.Fatal("room B blocked by room A")
	}
	close(e.resume)
	mustOK(t, <-done)
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if data.Sessions[as].Revision != 2 || data.Sessions[bs].Revision != 2 {
		t.Fatal("independent room commit was overwritten")
	}
}
func TestDelayedLifecycleCommandsRejected(t *testing.T) {
	h, rid, first := setup(t, &testengine.Engine{ID: "generation"}, &memory.Store{})
	finishSynthetic(t, h, rid, first)
	continueAll(t, h, rid, first)
	mustOK(t, command(h, "alice", "room.ready", rid))
	mustOK(t, command(h, "bob", "room.ready", rid))
	mustOK(t, command(h, "alice", "room.start", rid))
	out := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: "late", Type: "room.dissolve", RoomID: rid, SessionID: first})
	if out.Code != "STALE_SESSION" {
		t.Fatal(out)
	}
	h2, err := New(&memory.Store{}, &testengine.Engine{ID: "generation"})
	if err != nil {
		t.Fatal(err)
	}
	join := func(user string) {
		mustOK(t, h2.Do(ctx, user, Request{Protocol: "v1.0.0", ID: id(), Type: "match.join", Engine: "generation"}))
	}
	join("alice")
	join("bob")
	_, d, _ := h2.load(ctx)
	old := *d.Tickets["alice"]
	mustOK(t, command(h2, "alice", "match.cancel", ""))
	join("alice")
	join("carol")
	for _, kind := range []string{"match.cancel", "match.confirm"} {
		out = h2.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: kind, TicketID: old.ID, ReservationID: old.Reservation})
		if out.Code == "OK" {
			t.Fatal("stale ticket affected new queue")
		}
	}
}
func TestRecordConflictDoesNotPartiallyClaimUser(t *testing.T) {
	store := &memory.Store{}
	h, err := New(store, &testengine.Engine{ID: "claims"})
	if err != nil {
		t.Fatal(err)
	}
	a, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, other, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := h.binding("claims", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	r1 := newRoom(d, "same-user", binding, false, h.now())
	addMember(r1, "same-user")
	if err := h.allocateCode(d, r1, h.now()); err != nil {
		t.Fatal(err)
	}
	r2 := newRoom(other, "same-user", binding, false, h.now())
	addMember(r2, "same-user")
	if err := h.allocateCode(other, r2, h.now()); err != nil {
		t.Fatal(err)
	}
	if err = h.save(ctx, a, d); err != nil {
		t.Fatal(err)
	}
	if err = h.save(ctx, b, other); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("duplicate claim accepted", err)
	}
	_, saved, _ := h.load(context.Background())
	if len(saved.Rooms) != 1 {
		t.Fatal("partial room persisted")
	}
}
