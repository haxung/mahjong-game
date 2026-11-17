package main

import (
	"context"
	"encoding/json"
	"testing"

	"mahjong/internal/backend"
	"mahjong/internal/storage/memory"
)

func TestCurrentEngineRecoveryKeepsRoomBinding(t *testing.T) {
	ctx := context.Background()
	store := &memory.Store{}
	registry, err := engines()
	if err != nil {
		t.Fatal(err)
	}
	original, err := backend.NewWithRegistry(ctx, store, registry)
	if err != nil {
		t.Fatal(err)
	}
	create := func(h *backend.Host, prefix string) backend.Room {
		t.Helper()
		command := func(user, kind, rid string) backend.Response {
			joinCode := ""
			if kind == "room.join" {
				snap, err := h.Snapshot(ctx, prefix+"a")
				if err != nil {
					t.Fatal(err)
				}
				joinCode = snap.Rooms[0].JoinCode
			}
			out := h.Do(ctx, user, backend.Request{JoinCode: joinCode, Protocol: "v1.0.0", ID: kind + user, Type: kind, RoomID: rid, Engine: "riichi"})
			if out.Code != "OK" {
				t.Fatal(out)
			}
			return out
		}
		out := command(prefix+"a", "room.create", "")
		var r backend.Room
		if err := json.Unmarshal(out.Data, &r); err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"b", "c", "d"} {
			command(prefix+suffix, "room.join", r.ID)
		}
		for _, suffix := range []string{"a", "b", "c", "d"} {
			command(prefix+suffix, "room.ready", r.ID)
		}
		command(prefix+"a", "room.start", r.ID)
		snap, err := h.Snapshot(ctx, prefix+"a")
		if err != nil {
			t.Fatal(err)
		}
		return *snap.Rooms[0]
	}
	room := create(original, "existing-")
	before, err := original.Snapshot(ctx, "existing-a")
	if err != nil {
		t.Fatal(err)
	}
	upgraded, err := backend.NewWithRegistry(ctx, store, registry)
	if err != nil {
		t.Fatal(err)
	}
	if err = upgraded.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := upgraded.Snapshot(ctx, "existing-a")
	if err != nil {
		t.Fatal(err)
	}
	if after.Rooms[0].SessionID != room.SessionID || after.Rooms[0].Binding.Descriptor.EngineVersion != "v1.0.0" || string(before.Views[0].Observation.Public) != string(after.Views[0].Observation.Public) || before.Views[0].Commitments[0].Hash != after.Views[0].Commitments[0].Hash {
		t.Fatal("restart changed pinned game")
	}
	current := create(upgraded, "new-")
	if current.Binding.Descriptor.EngineVersion != "v1.0.0" || current.Binding.Descriptor.ViewVersion != "riichi/v1.0.0" || current.Binding.Rules.RulesetVersion != "v1.0.0" {
		t.Fatal(current.Binding)
	}
	if _, err = upgraded.Replay(ctx, "existing-a", room.SessionID, 0); err != nil {
		t.Fatal(err)
	}
}

func TestLepingIsRegisteredWithSeparateBinding(t *testing.T) {
	registry, err := engines()
	if err != nil {
		t.Fatal(err)
	}
	h, err := backend.NewWithRegistry(context.Background(), &memory.Store{}, registry)
	if err != nil {
		t.Fatal(err)
	}
	response := h.Do(context.Background(), "leping-user", backend.Request{Protocol: "v1.0.0", ID: "leping-room", Type: "room.create", Engine: "leping", Config: json.RawMessage(`{"hands":24}`)})
	if response.Code != "OK" {
		t.Fatal(response)
	}
	var room backend.Room
	if err := json.Unmarshal(response.Data, &room); err != nil {
		t.Fatal(err)
	}
	if room.Binding.Descriptor.EngineID != "leping" || room.Binding.Descriptor.StateVersion != "leping/v1.0.0" || room.Binding.Rules.RulesetVersion != "v1.0.0" || string(room.Binding.Rules.Config) != `{"hands":24,"payment_cap":40}` {
		t.Fatal(room.Binding)
	}
}
