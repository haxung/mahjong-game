package backend_test

import (
	"context"
	"encoding/json"
	"testing"

	"mahjong/internal/backend"
	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
	"mahjong/rules/riichi"
)

func TestRiichiInitialDealCommitment(t *testing.T) {
	engine, err := riichi.NewEngine(api.Digest([]byte("test-artifact")))
	if err != nil {
		t.Fatal(err)
	}
	host, err := backend.New(&memory.Store{}, engine)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	command := func(user, kind, rid string) backend.Response {
		joinCode := ""
		if kind == "room.join" {
			snapshot, err := host.Snapshot(ctx, "a")
			if err != nil {
				t.Fatal(err)
			}
			joinCode = snapshot.Rooms[0].JoinCode
		}
		out := host.Do(ctx, user, backend.Request{JoinCode: joinCode, Protocol: "v1.0.0", ID: kind + user, Type: kind, RoomID: rid, Engine: "riichi"})
		if out.Code != "OK" {
			t.Fatal(out)
		}
		return out
	}
	out := command("a", "room.create", "")
	var room backend.Room
	if err = json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"b", "c", "d"} {
		command(u, "room.join", room.ID)
	}
	for _, u := range []string{"a", "b", "c", "d"} {
		command(u, "room.ready", room.ID)
	}
	command("a", "room.start", room.ID)
	snapshot, err := host.Snapshot(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Views) != 1 || snapshot.Views[0].Status != "running" || len(snapshot.Views[0].Commitments) != 1 {
		t.Fatalf("initial commitment or deal missing: %+v", snapshot)
	}
	view := snapshot.Views[0]
	commitment := view.Commitments[0]
	if commitment.Context.HandID != view.SessionID+"/hand/1" || commitment.Context.Binding.Rules.RulesetID != "riichi-modern" {
		t.Fatal("wrong rule or hand binding")
	}
	if _, err = host.Verification(ctx, "a", view.SessionID); err == nil {
		t.Fatal("live session revealed materials")
	}
}
