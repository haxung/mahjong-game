package backend

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
	"mahjong/rules/leping"
)

func setupLeping(t *testing.T) (*Host, *memory.Store, *leping.Engine, string, string) {
	t.Helper()
	e, err := leping.NewEngine(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &memory.Store{}
	h, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	h.now = func() time.Time { return time.Unix(1000, 0) }
	response := h.Do(ctx, "a", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "leping"})
	mustOK(t, response)
	var room Room
	if err := json.Unmarshal(response.Data, &room); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"b", "c", "d"} {
		mustOK(t, command(h, u, "room.join", room.ID))
	}
	for _, u := range []string{"a", "b", "c", "d"} {
		mustOK(t, command(h, u, "room.ready", room.ID))
	}
	mustOK(t, command(h, "a", "room.start", room.ID))
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return h, store, e, room.ID, data.Rooms[room.ID].SessionID
}
func lepingDiscard(t *testing.T, h *Host, rid, sid string) {
	t.Helper()
	for _, user := range []string{"a", "b", "c", "d"} {
		snap, err := h.Snapshot(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		view := snap.Views[0]
		var pub struct {
			Decision string `json:"decision_id"`
			Bonus    int    `json:"bonus"`
		}
		if err := json.Unmarshal(view.Observation.Public, &pub); err != nil {
			t.Fatal(err)
		}
		for _, o := range view.Observation.Actions {
			if o.Type == "leping.discard" {
				var parameters struct {
					Tiles []int `json:"tiles"`
				}
				if err := json.Unmarshal(o.Parameters, &parameters); err != nil {
					t.Fatal(err)
				}
				// A nonbonus discard always leaves another nonbonus tile for ownership-tamper fixtures.
				if len(parameters.Tiles) != 1 || parameters.Tiles[0]/4 == pub.Bonus {
					continue
				}
				mustOK(t, h.Do(ctx, user, Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: rid, SessionID: sid, DecisionID: pub.Decision, ActionID: o.ID, Parameters: o.Parameters}))
				return
			}
		}
	}
	t.Fatal("no actor")
}
func TestLepingHostCommitmentRecoveryReplay(t *testing.T) {
	h, store, e, rid, sid := setupLeping(t)
	now := time.Unix(1000, 0)
	h.now = func() time.Time { return now }
	for range 8 {
		lepingDiscard(t, h, rid, sid)
		for range 1 {
			now = now.Add(time.Minute)
			if err := h.Tick(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	before, err := h.Snapshot(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	cold, err := New(store, e)
	if err != nil {
		t.Fatal(err)
	}
	cold.now = h.now
	if err := cold.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := cold.Snapshot(ctx, "a")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("recovered view mismatch", err)
	}
	if _, err := cold.Audit(ctx, "a", sid, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := cold.Replay(ctx, "a", sid, 0); err != nil {
		t.Fatal(err)
	}
	if len(after.Views) != 1 || len(after.Views[0].Commitments) != 1 {
		t.Fatal("missing deal commitment")
	}
	if _, err := cold.Verification(ctx, "a", sid); err == nil {
		t.Fatal("live verification exposed seed")
	}
}
func TestLepingAuditDetectsRehashedTileTampering(t *testing.T) {
	for _, kind := range []string{"future_wall", "opponent_hands", "discard"} {
		t.Run(kind, func(t *testing.T) {
			h, _, e, rid, sid := setupLeping(t)
			if kind == "discard" {
				lepingDiscard(t, h, rid, sid)
			}
			_, data, err := h.load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			session := data.Sessions[sid]
			rewriteAuditState(t, e, session, func(s map[string]any) {
				ps := s["Players"].([]any)
				switch kind {
				case "future_wall":
					w := s["Wall"].(map[string]any)
					front := auditInt(t, w["Front"])
					ts := w["Tiles"].([]any)
					ts[front], ts[front+1] = ts[front+1], ts[front]
				case "opponent_hands":
					turn := auditInt(t, s["Turn"])
					a := ps[(turn+1)%4].(map[string]any)["Hand"].([]any)
					b := ps[(turn+2)%4].(map[string]any)["Hand"].([]any)
					a[0], b[0] = b[0], a[0]
					sort.Slice(a, func(i, j int) bool { return auditInt(t, a[i]) < auditInt(t, a[j]) })
					sort.Slice(b, func(i, j int) bool { return auditInt(t, b[i]) < auditInt(t, b[j]) })
				case "discard":
					pending := s["Pending"].(map[string]any)
					p := ps[auditInt(t, pending["Seat"])].(map[string]any)
					hand := p["Hand"].([]any)
					r := p["River"].([]any)
					last := r[len(r)-1].(map[string]any)
					// Keep the bonus-discard invariant unchanged so only trusted input replay
					// can distinguish the forged ownership from the original deal.
					indicator := s["Wall"].(map[string]any)["Tiles"].([]any)[102]
					bonus, err := leping.NextBonus(leping.Type(auditInt(t, indicator) / 4))
					if err != nil {
						t.Fatal(err)
					}
					index := -1
					for i, x := range hand {
						if (auditInt(t, x)/4 == int(bonus)) == (auditInt(t, last["Tile"])/4 == int(bonus)) {
							index = i
							break
						}
					}
					if index < 0 {
						t.Fatal("no nonbonus swap")
					}
					hand[index], last["Tile"] = last["Tile"], hand[index]
					pending["Tile"] = last["Tile"]
					sort.Slice(hand, func(i, j int) bool { return auditInt(t, hand[i]) < auditInt(t, hand[j]) })
				}
			})
			injectSession(h, data.Sessions[sid])
			cold, err := New(h.store, e)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cold.Audit(ctx, "a", sid, nil); code(err) != "CORRUPT_STATE" {
				t.Fatal("tamper passed audit", err)
			}
			if err := cold.Recover(ctx); code(err) != "CORRUPT_STATE" {
				t.Fatal("tamper passed recovery", err)
			}
		})
	}
}

var _ api.Engine = (*leping.Engine)(nil)

func TestLepingSignedCheckpointRecoveryAndTamper(t *testing.T) {
	_, store, e, rid, sid := setupLeping(t)
	key := []byte(strings.Repeat("k", 32))
	signed := checkpointHost(t, store, e, key)
	if err := signed.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	counted := &checkpointCountingEngine{Engine: e}
	cold := checkpointHost(t, store, counted, key)
	if err := cold.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if counted.calls != 0 {
		t.Fatal("signed checkpoint did not reuse fast recovery")
	}
	lepingDiscard(t, cold, rid, sid)
	_, data, err := cold.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rewriteAuditState(t, e, data.Sessions[sid], func(s map[string]any) {
		w := s["Wall"].(map[string]any)
		front := auditInt(t, w["Front"])
		ts := w["Tiles"].([]any)
		ts[front], ts[front+1] = ts[front+1], ts[front]
	})
	injectSession(cold, data.Sessions[sid])
	forged := checkpointHost(t, cold.store, e, key)
	if err := forged.Recover(ctx); code(err) != "CORRUPT_STATE" {
		t.Fatal("signed checkpoint accepted rehashed tamper", err)
	}
}

func TestLepingRejectsUnsupportedBinding(t *testing.T) {
	h, _, engine, _, _ := setupLeping(t)
	spec, err := engine.Normalize(nil)
	if err != nil {
		t.Fatal(err)
	}
	binding := api.Binding{Descriptor: engine.Describe(), Rules: spec}
	binding.Descriptor.EngineVersion = "v2.0.0"
	binding.Descriptor.ImplementationID = "leping/v2.0.0"
	binding.Descriptor.StateVersion = "leping/v2.0.0"
	binding.Descriptor.EventVersion = "leping/v2.0.0"
	binding.Descriptor.ViewVersion = "leping/v2.0.0"
	if _, err := h.engine(binding); code(err) != "VERSION_UNSUPPORTED" {
		t.Fatal("unsupported binding was accepted or rewritten", err)
	}
	current, err := h.binding("leping", json.RawMessage(`{"payment_cap":80}`))
	if err != nil || current.Rules.RulesetVersion != "v1.0.0" {
		t.Fatal("current binding unavailable", err)
	}
}
