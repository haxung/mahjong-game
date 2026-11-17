package backend

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	bot "mahjong/internal/bot/riichi"
	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/sqlite"
	api "mahjong/pkg/engineapi"
	rules "mahjong/rules/riichi"
)

func botHost(t *testing.T, store storage.Store, policy BotPolicy) *Host {
	t.Helper()
	e, err := rules.NewEngine(rules.ImplementationDigest)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := NewRegistry([]api.Engine{e})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewWithRegistry(ctx, store, registry, WithBotPolicy("riichi", policy))
	if err != nil {
		t.Fatal(err)
	}
	return h
}
func trainingRoom(t *testing.T, h *Host, count int) Room {
	t.Helper()
	out := h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "riichi", BotCount: &count})
	mustOK(t, out)
	var r Room
	if err := json.Unmarshal(out.Data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}
func TestBotCountsAndOwnership(t *testing.T) {
	h := botHost(t, &memory.Store{}, bot.Policy{})
	r := trainingRoom(t, h, 1)
	for _, n := range []int{1, 2, 3, 0, 3} {
		out := h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.bots", RoomID: r.ID, BotCount: &n})
		mustOK(t, out)
		var changed Room
		_ = json.Unmarshal(out.Data, &changed)
		if len(changed.Members) != n+1 {
			t.Fatal(changed)
		}
		names := map[string]bool{}
		for _, m := range changed.Members {
			if m.Bot != "" {
				if !slices.Contains(botNames[:], m.Name) || names[m.Name] {
					t.Fatal("invalid or duplicated bot nickname", m)
				}
				names[m.Name] = true
			}
			if m.Bot != "" && (!m.Ready || !IsBotUser(m.User)) {
				t.Fatal(m)
			}
		}
	}
	for _, n := range []int{-1, 4} {
		out := h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.bots", RoomID: r.ID, BotCount: &n})
		if out.Code != "INVALID_PARAMETERS" {
			t.Fatal(out)
		}
	}
	zero := 0
	out := h.Do(ctx, "stranger", Request{Protocol: "v1.0.0", ID: id(), Type: "room.bots", RoomID: r.ID, BotCount: &zero})
	if out.Code != "FORBIDDEN" {
		t.Fatal(out)
	}
	if out = h.Do(ctx, "bot/forged", Request{Protocol: "v1.0.0", ID: id(), Type: "room.join", RoomID: r.ID}); out.Code != "UNAUTHENTICATED" {
		t.Fatal("bot identity impersonated", out)
	}
	mustOK(t, command(h, "human", "room.leave", r.ID))
	_, data, err := h.load(ctx)
	if err != nil || len(data.Rooms) != 0 {
		t.Fatal("last human left bot-only room", err)
	}
}
func TestBotsDoNotDisplaceHumansOrBecomeHost(t *testing.T) {
	h := botHost(t, &memory.Store{}, bot.Policy{})
	r := trainingRoom(t, h, 1)
	mustOK(t, command(h, "friend", "room.join", r.ID))
	zero := 0
	if out := h.Do(ctx, "friend", Request{Protocol: "v1.0.0", ID: id(), Type: "room.bots", RoomID: r.ID, BotCount: &zero}); out.Code != "FORBIDDEN" {
		t.Fatal("non-host changed bots", out)
	}
	three := 3
	if out := h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.bots", RoomID: r.ID, BotCount: &three}); out.Code != "ROOM_FULL" {
		t.Fatal(out)
	}
	mustOK(t, command(h, "human", "room.leave", r.ID))
	snapshot, err := h.Snapshot(ctx, "friend")
	if err != nil || snapshot.Rooms[0].Host != "friend" {
		t.Fatal("bot became host", err)
	}
}
func startTraining(t *testing.T, h *Host) Room {
	t.Helper()
	r := trainingRoom(t, h, 3)
	mustOK(t, command(h, "human", "room.ready", r.ID))
	mustOK(t, command(h, "human", "room.start", r.ID))
	snapshot, err := h.Snapshot(ctx, "human")
	if err != nil {
		t.Fatal(err)
	}
	return *snapshot.Rooms[0]
}
func TestTrainingSQLiteRecoveryAndBotActions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "training.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	h := botHost(t, store, bot.Policy{})
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	r := startTraining(t, h)
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before := data.Sessions[r.SessionID].Deals[0].Commitment.Hash
	savedMembers := copyPersisted(data.Sessions[r.SessionID].Members)
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	h = botHost(t, store, bot.Policy{})
	h.now = func() time.Time { return now }
	if err = h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	botActions := 0
	for range 35 {
		now = now.Add(time.Second)
		h.TouchPresence("human")
		if err = h.Tick(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		snapshot, err := h.Snapshot(ctx, "human")
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Views) > 0 && len(snapshot.Views[0].Observation.Actions) > 0 {
			v := snapshot.Views[0]
			option := v.Observation.Actions[0]
			var public struct {
				Decision string `json:"decision_id"`
			}
			_ = json.Unmarshal(v.Observation.Public, &public)
			mustOK(t, h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: r.ID, SessionID: r.SessionID, DecisionID: public.Decision, ActionID: option.ID, Parameters: option.Parameters}))
		}
	}
	_, data, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[r.SessionID]
	if !slices.Equal(savedMembers, s.Members) {
		t.Fatal("recovery changed original nicknames")
	}
	for _, commit := range s.History {
		if commit.Input != nil && commit.Input.Action != nil && commit.Input.Action.SeatID != "0" {
			botActions++
		}
	}
	if botActions < 3 || s.Deals[0].Commitment.Hash != before {
		t.Fatal("bots did not play, or restart changed commitment", botActions)
	}
	if _, err = h.Replay(ctx, "human", s.ID, 0); err != nil {
		t.Fatal(err)
	}
	engine, err := rules.NewEngine(rules.ImplementationDigest)
	if err != nil {
		t.Fatal(err)
	}
	missing, err := New(store, engine)
	if err != nil {
		t.Fatal(err)
	}
	if err = missing.Recover(ctx); code(err) != "VERSION_UNSUPPORTED" {
		t.Fatal("missing strategy accepted", err)
	}
	zero := 0
	if out := h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.bots", RoomID: r.ID, BotCount: &zero}); out.Code != "INVALID_STATE" {
		t.Fatal("changed running bots", out)
	}
	mustOK(t, h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.dissolve", RoomID: r.ID, SessionID: r.SessionID}))
	_, data, err = h.load(ctx)
	if err != nil || len(data.Rooms) != 0 || data.Sessions[s.ID].Status != "cancelled" {
		t.Fatal("bots blocked human cancellation", err)
	}
	cold := botHost(t, store, bot.Policy{})
	if err = cold.Recover(ctx); err != nil {
		t.Fatal("training cancellation invalid after restart", err)
	}
}
func TestBotsDoNotKeepOfflineRoomAlive(t *testing.T) {
	h := botHost(t, &memory.Store{}, bot.Policy{})
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	r := startTraining(t, h)
	now = now.Add(OfflineGrace + time.Second)
	for _, m := range r.Members {
		if m.Bot != "" {
			h.TouchPresence(m.User)
		}
	}
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, data, err := h.load(ctx)
	if err != nil || len(data.Rooms) != 0 {
		t.Fatal("bots kept offline room alive", err)
	}
}

type blockingBot struct {
	started, finish chan struct{}
	once            sync.Once
}

func (*blockingBot) ID() string { return bot.Version }
func (p *blockingBot) Choose(ctx context.Context, _ api.SeatID, obs api.Observation) (api.ActionOption, error) {
	p.once.Do(func() { close(p.started) })
	select {
	case <-p.finish:
		return obs.Actions[0], nil
	case <-ctx.Done():
		return api.ActionOption{}, ctx.Err()
	}
}
func TestBotComputationDoesNotHoldRoomLock(t *testing.T) {
	p := &blockingBot{started: make(chan struct{}), finish: make(chan struct{})}
	h := botHost(t, &memory.Store{}, p)
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	r := startTraining(t, h)
	now = now.Add(time.Second)
	// If the initial turn belongs to the human, advance it once.
	snapshot, err := h.Snapshot(ctx, "human")
	if err != nil {
		t.Fatal(err)
	}
	v := snapshot.Views[0]
	if len(v.Observation.Actions) > 0 {
		var public struct {
			Decision string `json:"decision_id"`
		}
		_ = json.Unmarshal(v.Observation.Public, &public)
		a := v.Observation.Actions[0]
		mustOK(t, h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: r.ID, SessionID: r.SessionID, DecisionID: public.Decision, ActionID: a.ID, Parameters: a.Parameters}))
		now = now.Add(time.Second)
	}
	done := make(chan error, 1)
	go func() { done <- h.tickBots(ctx, r.ID) }()
	select {
	case <-p.started:
	case <-time.After(time.Second):
		t.Fatal("bot not scheduled")
	}
	timeout, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if _, err = h.Snapshot(timeout, "human"); err != nil {
		t.Fatal("AI held room lock", err)
	}
	mustOK(t, h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.dissolve", RoomID: r.ID, SessionID: r.SessionID}))
	close(p.finish)
	if err = <-done; err != nil && code(err) != "ROOM_NOT_FOUND" {
		t.Fatal(err)
	}
}

type timeoutBot struct{}

func (timeoutBot) ID() string { return bot.Version }
func (timeoutBot) Choose(context.Context, api.SeatID, api.Observation) (api.ActionOption, error) {
	return api.ActionOption{}, context.DeadlineExceeded
}
func TestBotFailureFallsBackToEngineTimeout(t *testing.T) {
	h := botHost(t, &memory.Store{}, timeoutBot{})
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	r := startTraining(t, h)
	now = now.Add(time.Second)
	snapshot, err := h.Snapshot(ctx, "human")
	if err != nil {
		t.Fatal(err)
	}
	v := snapshot.Views[0]
	if len(v.Observation.Actions) > 0 {
		var public struct {
			Decision string `json:"decision_id"`
		}
		_ = json.Unmarshal(v.Observation.Public, &public)
		a := v.Observation.Actions[0]
		mustOK(t, h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "game.action", RoomID: r.ID, SessionID: r.SessionID, DecisionID: public.Decision, ActionID: a.ID, Parameters: a.Parameters}))
		now = now.Add(time.Second)
	}
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before := data.Sessions[r.SessionID].Revision
	if err = h.tickBots(ctx, r.ID); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("missing failed inference", err)
	}
	_, data, err = h.load(ctx)
	if err != nil || data.Sessions[r.SessionID].Revision != before {
		t.Fatal("failed inference changed game", err)
	}
	now = now.Add(30 * time.Second)
	if err = h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, data, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := data.Sessions[r.SessionID]
	if s.Revision <= before || s.History[len(s.History)-1].Input == nil || s.History[len(s.History)-1].Input.Kind != "timeout" {
		t.Fatal("engine fallback did not advance")
	}
}
func TestTrainingVotesCountOnlyHumans(t *testing.T) {
	h := botHost(t, &memory.Store{}, bot.Policy{})
	r := trainingRoom(t, h, 2)
	mustOK(t, command(h, "friend", "room.join", r.ID))
	mustOK(t, command(h, "human", "room.ready", r.ID))
	mustOK(t, command(h, "friend", "room.ready", r.ID))
	mustOK(t, command(h, "human", "room.start", r.ID))
	snapshot, err := h.Snapshot(ctx, "human")
	if err != nil {
		t.Fatal(err)
	}
	sid := snapshot.Rooms[0].SessionID
	mustOK(t, h.Do(ctx, "human", Request{Protocol: "v1.0.0", ID: id(), Type: "room.dissolve", RoomID: r.ID, SessionID: sid}))
	snapshot, err = h.Snapshot(ctx, "friend")
	if err != nil || len(snapshot.Rooms) != 1 || snapshot.Rooms[0].Dissolution.Required != 2 {
		t.Fatal("bot counted as voter or human removed", err)
	}
	mustOK(t, h.Do(ctx, "friend", Request{Protocol: "v1.0.0", ID: id(), Type: "room.dissolve", RoomID: r.ID, SessionID: sid}))
	if _, err = h.Audit(ctx, "human", sid, nil); err != nil {
		t.Fatal("human-only ballot failed audit", err)
	}
}
