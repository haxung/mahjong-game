package backend

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
	"mahjong/rules/riichi"
)

func TestRiichiHostActionsRecoveryAndReplay(t *testing.T) {
	e, err := riichi.NewEngine(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &memory.Store{}
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	h.now = func() time.Time { return now }
	created := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "riichi"})
	mustOK(t, created)
	var room Room
	if err = json.Unmarshal(created.Data, &room); err != nil {
		t.Fatal(err)
	}
	users := []string{"alice", "bob", "carol", "dave"}
	for _, user := range users[1:] {
		mustOK(t, command(h, user, "room.join", room.ID))
	}
	for _, user := range users {
		mustOK(t, command(h, user, "room.ready", room.ID))
	}
	mustOK(t, command(h, "alice", "room.start", room.ID))
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sid := data.Rooms[room.ID].SessionID
	// Drive actual rule actions exclusively through the host's public command path.
	for step := 0; step < 16; step++ {
		acted := false
		for _, user := range users {
			snapshot, err := h.Snapshot(ctx, user)
			if err != nil || len(snapshot.Views) != 1 {
				t.Fatal(err)
			}
			view := snapshot.Views[0]
			if len(view.Observation.Actions) == 0 {
				continue
			}
			var public struct {
				DecisionID string `json:"decision_id"`
			}
			if err = json.Unmarshal(view.Observation.Public, &public); err != nil {
				t.Fatal(err)
			}
			chosen := view.Observation.Actions[0]
			for _, option := range view.Observation.Actions {
				if option.Type == "riichi.discard" || option.Type == "riichi.pass" {
					chosen = option
					break
				}
			}
			request := Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: room.ID, SessionID: sid, DecisionID: public.DecisionID, ActionID: chosen.ID, Parameters: json.RawMessage(`{}`)}
			mustOK(t, h.Do(ctx, user, request))
			mustOK(t, h.Do(ctx, user, request))
			acted = true
			break
		}
		if !acted {
			now = now.Add(time.Minute)
			if err = h.Tick(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Reach a second committed hand through the host's timer and entropy path.
	advanced := false
	for step := 0; step < 400; step++ {
		_, current, err := h.load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		session := current.Sessions[sid]
		if session.Status == "paused" {
			t.Fatal("real engine paused during scheduled play")
		}
		if len(session.Deals) >= 2 && session.PendingDeal == "" && session.Runtime.Entropy == nil {
			advanced = true
			break
		}
		now = now.Add(time.Minute)
		if err = h.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !advanced {
		t.Fatal("host did not commit a second hand")
	}
	before, err := h.Snapshot(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	restored, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	restored.now = h.now
	if err = restored.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := restored.Snapshot(ctx, "alice")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("recovered view differs", err)
	}
	_, data, err = restored.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	session := data.Sessions[sid]
	total := int64(0)
	for _, account := range session.Accounts {
		total += account.Balance
	}
	if total != 100000 {
		t.Fatal("host ledger conservation", total)
	}
	replay, err := restored.Replay(ctx, "alice", sid, len(session.History)-1)
	if err != nil || !reflect.DeepEqual(replay.Observation, after.Views[0].Observation) {
		t.Fatal("replay mismatch", err)
	}
	if _, err = restored.Replay(ctx, "outsider", sid, 0); err == nil {
		t.Fatal("unauthorized replay")
	}
	// The same fixed engine binding remains usable after restarting its host.
	if session.Binding.Descriptor.APIVersion != api.Version || session.Binding.Rules.RulesetVersion != riichi.RuleVersion {
		t.Fatal("wrong frozen binding")
	}
}
