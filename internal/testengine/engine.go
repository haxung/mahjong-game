// Package testengine supplies a synthetic engine for host contract tests only.
package testengine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	api "mahjong/pkg/engineapi"
)

type Engine struct {
	ID        string
	BadLedger bool
	Crash     bool
	Entropy   bool
	Dealer    api.SeatID
}
type state struct {
	Step    int        `json:"step"`
	Private string     `json:"secret"`
	HandID  string     `json:"hand_id"`
	Dealer  api.SeatID `json:"dealer"`
}

func (e *Engine) Describe() api.Descriptor {
	return api.Descriptor{ImplementationID: "test/" + e.ID + "/v1.0.0", DealProtocol: api.DealProtocol, EngineID: e.ID, EngineVersion: "v1.0.0", ArtifactDigest: "test-" + e.ID, APIVersion: api.Version, StateVersion: "v1.0.0", EventVersion: "v1.0.0", ViewVersion: "v1.0.0", MinSeats: 2, MaxSeats: 2}
}
func (e *Engine) Normalize(json.RawMessage) (api.RuleSpec, error) {
	b := json.RawMessage(`{}`)
	return api.RuleSpec{RulesetID: e.ID, RulesetVersion: "v1.0.0", Config: b, ConfigHash: hash(b), MatchKey: e.ID, SeatCount: 2}, nil
}
func hash(b []byte) string { v := sha256.Sum256(b); return hex.EncodeToString(v[:]) }
func (e *Engine) Start(r api.StartRequest) (api.Transition, error) {
	s := state{Private: "never-broadcast", Dealer: e.Dealer, HandID: r.HandID}
	t := e.transition(s, 0)
	t.InitialAccounts = []api.Account{{ID: "0", Unit: "points", Balance: 100}, {ID: "1", Unit: "points", Balance: 100}}
	t.LifecycleChanges = []api.Lifecycle{{Kind: "session_started"}, {Kind: "hand_started", Progress: &api.Progress{HandID: r.HandID, Dealer: e.Dealer}}}
	if e.Entropy {
		t.LifecycleChanges = append(t.LifecycleChanges, api.Lifecycle{Kind: "hand_ended", Result: json.RawMessage(`{"reason":"entropy"}`)})
	}
	return t, nil
}
func (e *Engine) Handle(v api.State, in api.Input) (api.Transition, error) {
	if e.Crash {
		panic("private internal detail")
	}
	s := v.(state)
	if in.Kind == "player_action" && in.Action.ActionID != "take" {
		return api.Transition{}, &api.Error{Code: "ILLEGAL_ACTION"}
	}
	if in.Entropy != nil {
		s.HandID = s.HandID + "/next"
	}
	s.Step++
	t := e.transition(s, in.ExpectedRevision)
	if in.Entropy != nil {
		t.LifecycleChanges = []api.Lifecycle{{Kind: "hand_started", Progress: &api.Progress{HandID: s.HandID, Dealer: e.Dealer}}}
	}
	if s.Step == 1 {
		amount := int64(10)
		if e.BadLedger {
			amount = -1
		}
		t.LedgerBatches = []api.LedgerBatch{{ID: "immediate", Reason: "test", Unit: "points", Transfers: []api.Transfer{{From: "0", To: "1", Amount: amount}}}}
	}
	if s.Step >= 2 {
		t.Runtime = api.Runtime{}
		t.LifecycleChanges = []api.Lifecycle{{Kind: "hand_ended", Result: json.RawMessage(`{"reason":"test"}`)}, {Kind: "session_ended", Result: json.RawMessage(`{"ranking":["1","0"]}`)}}
	}
	return t, nil
}
func (e *Engine) transition(s state, base uint64) api.Transition {
	b, _ := json.Marshal(s)
	r := api.Runtime{Decisions: []api.Decision{{ID: fmt.Sprintf("d%d", s.Step), Actors: []api.SeatID{"0", "1"}, DeadlineClass: "response"}}}
	if e.Entropy && s.Step == 0 {
		r = api.Runtime{Entropy: &api.EntropyRequest{ID: "seed", Size: 32, HandID: s.HandID + "/next"}}
	}
	return api.Transition{BaseRevision: base, NextRevision: base + 1, NextState: s, Events: []api.Event{{Type: "state", Version: "v1.0.0", Data: b}}, Runtime: r}
}
func (e *Engine) Observe(v api.State, viewer api.Viewer) (api.Observation, error) {
	s := v.(state)
	return api.Observation{Version: "v1.0.0", Public: json.RawMessage(fmt.Sprintf(`{"step":%d,"dealer":%q}`, s.Step, s.Dealer)), Private: json.RawMessage(fmt.Sprintf(`{"seat":%q}`, viewer.SeatID)), Actions: []api.ActionOption{{ID: "take", Type: e.ID + ".take"}}}, nil
}
func (e *Engine) Encode(v api.State) (api.StateBlob, error) {
	b, err := json.Marshal(v)
	return api.StateBlob{Version: "v1.0.0", Data: b, Digest: hash(b)}, err
}
func (e *Engine) Decode(b api.StateBlob) (api.State, error) {
	var s state
	err := json.Unmarshal(b.Data, &s)
	return s, err
}
func (e *Engine) Reduce(_ api.State, ev api.Event) (api.State, error) {
	var s state
	err := json.Unmarshal(ev.Data, &s)
	return s, err
}
