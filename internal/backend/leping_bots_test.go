package backend

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	bot "mahjong/internal/bot/leping"
	"mahjong/internal/storage"
	"mahjong/internal/storage/sqlite"
	api "mahjong/pkg/engineapi"
	rules "mahjong/rules/leping"
)

func lepingBotHost(t *testing.T, store storage.Store, withPolicy bool) *Host {
	t.Helper()
	e, err := rules.NewEngine(rules.ImplementationDigest)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := NewRegistry([]api.Engine{e})
	if err != nil {
		t.Fatal(err)
	}
	options := []HostOption{WithBotDelay(0)}
	if withPolicy {
		options = append(options, WithBotPolicy("leping", bot.Policy{}))
	}
	h, err := NewWithRegistry(ctx, store, registry, options...)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
func TestLepingBotsSQLiteRecoveryAndPolicyBinding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "leping-bots.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	h := lepingBotHost(t, store, true)
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	count := 3
	result := h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "leping", Config: json.RawMessage(`{"hands":24,"payment_cap":80}`), BotCount: &count})
	mustOK(t, result)
	var room Room
	if err := json.Unmarshal(result.Data, &room); err != nil {
		t.Fatal(err)
	}
	mustOK(t, command(h, "human", "room.ready", room.ID))
	mustOK(t, command(h, "human", "room.start", room.ID))
	snap, err := h.Snapshot(ctx, "human")
	if err != nil {
		t.Fatal(err)
	}
	sid := snap.Rooms[0].SessionID
	for step := 0; step < 100; step++ {
		now = now.Add(100 * time.Millisecond)
		h.TouchPresence("human")
		if err := h.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		snap, err = h.Snapshot(ctx, "human")
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Views) == 0 {
			break
		}
		r, v := snap.Rooms[0], snap.Views[0]
		if r.Continuation != nil {
			mustOK(t, h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "game.continue", RoomID: r.ID, SessionID: v.SessionID, ContinuationID: r.Continuation.ID}))
		} else if len(v.Observation.Actions) > 0 {
			selected, err := (bot.Policy{}).Choose(ctx, "0", v.Observation)
			if err != nil {
				t.Fatal(err)
			}
			var public struct {
				Decision string `json:"decision_id"`
			}
			if err := json.Unmarshal(v.Observation.Public, &public); err != nil {
				t.Fatal(err)
			}
			mustOK(t, h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: r.ID, SessionID: v.SessionID, DecisionID: public.Decision, ActionID: selected.ID, Parameters: selected.Parameters}))
		}
		if step == 35 {
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			store, err = sqlite.Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			h = lepingBotHost(t, store, true)
			h.now = func() time.Time { return now }
			if err := h.Recover(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	session := data.Sessions[sid]
	botActions := 0
	for _, m := range session.Members {
		if m.Bot != "" && m.Bot != bot.Version {
			t.Fatal("policy binding changed", m)
		}
	}
	for _, commit := range session.History {
		if commit.Input != nil && commit.Input.Action != nil && commit.Input.Action.SeatID != "0" {
			botActions++
		}
	}
	if botActions == 0 {
		t.Fatal("no real bot actions")
	}
	total := int64(0)
	for _, account := range session.Accounts {
		total += account.Balance
	}
	if total != 0 {
		t.Fatal("points not conserved", total)
	}
	if _, err := h.Audit(ctx, "human", sid, nil); err != nil {
		t.Fatal(err)
	}
	before, err := store.Read(ctx, storage.Query{Scope: storage.RecoveryScope})
	if err != nil {
		t.Fatal(err)
	}
	absent := lepingBotHost(t, store, false)
	if err := absent.Recover(ctx); code(err) != "VERSION_UNSUPPORTED" {
		t.Fatal("missing strategy accepted", err)
	}
	after, err := store.Read(ctx, storage.Query{Scope: storage.RecoveryScope})
	if err != nil || string(jsonBytes(before)) != string(jsonBytes(after)) {
		t.Fatal("failed recovery changed evidence", err)
	}
}
