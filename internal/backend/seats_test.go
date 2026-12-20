package backend

import (
	"encoding/json"
	"path/filepath"
	"testing"

	bot "mahjong/internal/bot/riichi"
	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/sqlite"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
)

func seatCommand(h *Host, user, rid string, seat api.SeatID, target string) Response {
	return h.Do(ctx, user, Request{Protocol: ProtocolVersion, ID: id(), Type: "room.seat", RoomID: rid, TargetSeat: seat, TargetUser: &target})
}

func TestWaitingSeatSwapPersistence(t *testing.T) {
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "seats.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	}()
	e := &testengine.Engine{ID: "codes"}
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	room := createCodeRoom(t, h, "alice")
	mustOK(t, command(h, "alice", "room.ready", room.ID))
	mustOK(t, seatCommand(h, "alice", room.ID, "1", ""))
	mustOK(t, command(h, "bob", "room.join", room.ID))
	if out := seatCommand(h, "alice", room.ID, "0", ""); out.Code != "STALE_SWAP" {
		t.Fatal(out)
	}
	out := seatCommand(h, "alice", room.ID, "0", "bob")
	mustOK(t, out)
	if err := json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	if room.SeatSwap == nil || room.Members[0].Seat != "1" || room.Members[0].Ready {
		t.Fatal(room)
	}
	swapID := room.SeatSwap.ID
	// A fresh host must still see the request and be able to commit the exchange.
	h, err = New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	q := Request{Protocol: ProtocolVersion, ID: id(), Type: "room.swap.accept", RoomID: room.ID, SwapID: swapID}
	if out := h.Do(ctx, "alice", q); out.Code != "FORBIDDEN" {
		t.Fatal(out)
	}
	out = h.Do(ctx, "bob", q)
	mustOK(t, out)
	room = Room{}
	if err := json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	if room.SeatSwap != nil || room.Members[0].Seat != "0" || room.Members[1].Seat != "1" {
		t.Fatal(room)
	}
	mustOK(t, h.Do(ctx, "bob", q))
	q.ID = id()
	if out := h.Do(ctx, "bob", q); out.Code != "STALE_SWAP" {
		t.Fatal(out)
	}
	mustOK(t, command(h, "alice", "room.ready", room.ID))
	mustOK(t, command(h, "bob", "room.ready", room.ID))
	out = command(h, "alice", "room.start", room.ID)
	mustOK(t, out)
	if err := json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	mustOK(t, action(h, "alice", room.ID, room.SessionID, "d0", id()))
	mustOK(t, action(h, "bob", room.ID, room.SessionID, "d1", id()))
	if out := seatCommand(h, "alice", room.ID, "1", "bob"); out.Code != "INVALID_STATE" {
		t.Fatal(out)
	}
	continueAll(t, h, room.ID, room.SessionID)
	h, err = New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := h.Snapshot(ctx, "alice")
	if err != nil || len(snap.Rooms) != 1 || snap.Rooms[0].Status != "waiting" {
		t.Fatal(snap, err)
	}
	out = seatCommand(h, "alice", room.ID, "1", "bob")
	mustOK(t, out)
	room = Room{}
	if err := json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	if room.SeatSwap == nil {
		t.Fatal(room)
	}
	q = Request{Protocol: ProtocolVersion, ID: id(), Type: "room.swap.accept", RoomID: room.ID, SwapID: room.SeatSwap.ID}
	mustOK(t, h.Do(ctx, "bob", q))
	snap, err = h.Snapshot(ctx, "alice")
	if err != nil || snap.Rooms[0].Members[0].Seat != "1" {
		t.Fatal(snap, err)
	}
}

func TestTrainingSeatChange(t *testing.T) {
	h := botHost(t, &memory.Store{}, bot.Policy{})
	room := trainingRoom(t, h, 1)
	mustOK(t, seatCommand(h, "human", room.ID, "1", room.Members[1].User))
	mustOK(t, seatCommand(h, "human", room.ID, "3", ""))
	count := 3
	mustOK(t, h.Do(ctx, "human", Request{Protocol: ProtocolVersion, ID: id(), Type: "room.bots", RoomID: room.ID, BotCount: &count}))
	snap, err := h.Snapshot(ctx, "human")
	if err != nil {
		t.Fatal(err)
	}
	room = *snap.Rooms[0]
	var target Member
	for _, m := range room.Members {
		if m.Seat == "0" {
			target = m
		}
	}
	mustOK(t, seatCommand(h, "human", room.ID, "0", target.User))
	mustOK(t, command(h, "human", "room.ready", room.ID))
	mustOK(t, command(h, "human", "room.start", room.ID))
	snap, err = h.Snapshot(ctx, "human")
	if err != nil {
		t.Fatal(err)
	}
	if out := seatCommand(h, "human", room.ID, "1", ""); out.Code != "INVALID_STATE" {
		t.Fatal(out)
	}
	if snap.Rooms[0].Status != "running" {
		t.Fatal(snap)
	}
}
