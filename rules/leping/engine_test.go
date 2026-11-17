package leping

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	api "mahjong/pkg/engineapi"
)

func start(t *testing.T, hands int, seed byte) (*Engine, api.Transition, api.StartRequest) {
	t.Helper()
	e, err := NewEngine(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := e.Normalize(json.RawMessage(fmt.Sprintf(`{"hands":%d}`, hands)))
	if err != nil {
		t.Fatal(err)
	}
	r := api.StartRequest{SessionID: "test", HandID: "test/hand/1", Seats: []api.SeatID{"A", "B", "C", "D"}, Rules: spec, Initialization: json.RawMessage(`{"dealer":0}`), RandomMaterial: bytes.Repeat([]byte{seed}, 32)}
	tr, err := e.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	return e, tr, r
}
func inputAction(t *testing.T, e *Engine, s *state, seat int, kind string) api.Input {
	t.Helper()
	for _, o := range s.options(seat) {
		if o.Type == "leping."+kind {
			return api.Input{ID: fmt.Sprintf("input/%d", s.Revision), ExpectedRevision: s.Revision, Kind: "player_action", Action: &api.PlayerAction{SeatID: s.Seats[seat], DecisionID: s.id("decision"), ActionID: o.ID, Parameters: o.Parameters}}
		}
	}
	t.Fatalf("no %s seat=%d phase=%s", kind, seat, s.Phase)
	return api.Input{}
}
func apply(t *testing.T, e *Engine, s *state, in api.Input) *state {
	t.Helper()
	before, err := e.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := e.Handle(s, in)
	if err != nil {
		t.Fatalf("%s phase=%s rev=%d: %v", in.Kind, s.Phase, s.Revision, err)
	}
	unchanged, err := e.Encode(s)
	if err != nil || !reflect.DeepEqual(before, unchanged) {
		t.Fatal("mutated input")
	}
	reduced, err := e.Reduce(s, tr.Events[0])
	if err != nil {
		t.Fatal(err)
	}
	blob, err := e.Encode(tr.NextState)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := e.Encode(reduced)
	if err != nil || !reflect.DeepEqual(blob, rb) {
		t.Fatal("reduction mismatch")
	}
	decoded, err := e.Decode(blob)
	if err != nil {
		t.Fatal(err)
	}
	db, err := e.Encode(decoded)
	if err != nil || !reflect.DeepEqual(blob, db) {
		t.Fatal("decode mismatch")
	}
	return tr.NextState.(*state)
}
func TestFullSessionsDeterministicReplay(t *testing.T) {
	for _, limit := range []int{16, 24} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			e, tr, r := start(t, limit, byte(limit))
			s := tr.NextState.(*state)
			again, err := e.Start(r)
			if err != nil || !reflect.DeepEqual(again, tr) {
				t.Fatal("nondeterministic start")
			}
			replay, err := e.Reduce(nil, tr.Events[0])
			if err != nil {
				t.Fatal(err)
			}
			rb, _ := e.Encode(replay)
			sb, _ := e.Encode(s)
			if !reflect.DeepEqual(rb, sb) {
				t.Fatal("initial replay")
			}
			ended := 0
			for steps := 0; s.Phase != "ended"; steps++ {
				if steps > 15000 {
					t.Fatal("did not terminate")
				}
				in := api.Input{ID: fmt.Sprintf("input/%d", s.Revision), ExpectedRevision: s.Revision}
				switch s.Phase {
				case "turn", "kan_choice", "response":
					in.Kind = "timeout"
					in.Timeout = &api.Timeout{DecisionID: s.id("decision"), Generation: s.Generation}
				case "settlement":
					ended++
					in.Kind = "continue"
					in.ContinueID = s.id("continue")
				case "entropy":
					in.Kind = "entropy"
					in.Entropy = &api.Entropy{RequestID: s.id("entropy"), Material: bytes.Repeat([]byte{byte(s.Hand)}, 32)}
				default:
					t.Fatal(s.Phase)
				}
				tr, err := e.Handle(s, in)
				if err != nil {
					t.Fatalf("step=%d phase=%s: %v", steps, s.Phase, err)
				}
				for _, b := range tr.LedgerBatches {
					for _, p := range b.Transfers {
						if p.Amount > 40 || p.Amount < 1 {
							t.Fatal("invalid payment")
						}
					}
				}
				if steps%31 == 0 {
					s = apply(t, e, s, in)
				} else {
					s = tr.NextState.(*state)
				}
			}
			if s.Hand != limit || ended != limit-1 {
				t.Fatalf("hands=%d settlements=%d", s.Hand, ended)
			}
		})
	}
}
func TestDealOwnershipAndViews(t *testing.T) {
	e, tr, _ := start(t, 16, 7)
	s := tr.NextState.(*state)
	for i, p := range s.Players {
		want := 13
		if i == 0 {
			want = 14
		}
		if len(p.Hand) != want {
			t.Fatalf("seat %d size %d", i, len(p.Hand))
		}
	}
	if s.Wall.Front != 53 || s.Wall.remaining() != 49 {
		t.Fatal("wrong wall size")
	}
	public, err := e.Observe(s, api.Viewer{Public: true})
	if err != nil || len(public.Private) != 0 || len(public.Actions) != 0 {
		t.Fatal("public leaks private actions")
	}
	var pub struct{ Players []visiblePlayer }
	if err := json.Unmarshal(public.Public, &pub); err != nil {
		t.Fatal(err)
	}
	for _, p := range pub.Players {
		if len(p.Hand) != 0 {
			t.Fatal("hidden hand leaked")
		}
	}
	own, err := e.Observe(s, api.Viewer{SeatID: "A"})
	if err != nil || len(own.Actions) == 0 {
		t.Fatal("own actions missing")
	}
	if _, err := e.Observe(s, api.Viewer{SeatID: "intruder"}); err == nil {
		t.Fatal("unknown viewer")
	}
}
func TestTamperedStateAndActionsRejected(t *testing.T) {
	e, tr, _ := start(t, 16, 9)
	s := tr.NextState.(*state)
	tests := []struct {
		name   string
		mutate func(*state)
	}{
		{"duplicate hand", func(n *state) { n.Players[0].Hand[0] = n.Players[1].Hand[0] }},
		{"undrawn tile", func(n *state) { n.Players[0].Hand[0] = n.Wall.Tiles[100] }},
		{"wall duplicate", func(n *state) { n.Wall.Tiles[100] = n.Wall.Tiles[101] }},
		{"missing discard", func(n *state) { n.Players[0].River = append(n.Players[0].River, riverTile{Tile: n.Players[0].Hand[0]}) }},
		{"bonus counter", func(n *state) { n.Players[0].BonusDiscards++ }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := clone(s)
			if err != nil {
				t.Fatal(err)
			}
			tt.mutate(n)
			blob, err := api.NewStateBlob(schema, n)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.Decode(blob); err == nil {
				t.Fatal("tamper accepted with recomputed digest")
			}
		})
	}
	in := inputAction(t, e, s, 0, "discard")
	in.Action.Parameters = json.RawMessage(`{"Kind":"discard","Tiles":[135],"Meld":0}`)
	if _, err := e.Handle(s, in); err == nil {
		t.Fatal("forged tile accepted")
	}
	in = inputAction(t, e, s, 0, "discard")
	in.ExpectedRevision--
	if _, err := e.Handle(s, in); err == nil {
		t.Fatal("stale revision accepted")
	}
	in = inputAction(t, e, s, 0, "discard")
	in.Action.SeatID = "B"
	if _, err := e.Handle(s, in); err == nil {
		t.Fatal("stolen action accepted")
	}
}
func TestConfigurationStrict(t *testing.T) {
	e, _, _ := start(t, 16, 1)
	for _, raw := range []string{`null`, `[]`, `{"hands":null}`, `{"hands":17}`, `{"hands":16,"wall":[]}`, `{"dealer":0}`} {
		if _, err := e.Normalize([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestLegalPlayWithCallsAndWins(t *testing.T) {
	for seed := byte(1); seed <= 8; seed++ {
		e, tr, _ := start(t, 16, seed)
		s := tr.NextState.(*state)
		for step := 0; step < 1200 && s.Hand < 4 && s.Phase != "ended"; step++ {
			in := api.Input{ID: fmt.Sprintf("mixed/%d", s.Revision), ExpectedRevision: s.Revision}
			switch s.Phase {
			case "turn", "kan_choice", "response":
				seat := -1
				for i, a := range s.Actors {
					if a && s.Choices[i] == nil {
						seat = i
						break
					}
				}
				if seat < 0 {
					t.Fatal("no actor")
				}
				options := s.options(seat)
				if len(options) == 0 {
					t.Fatal("no legal actions")
				}
				chosen := options[(step+int(seed))%len(options)]
				for _, o := range options {
					if o.Type == "leping.tsumo" || o.Type == "leping.ron" || o.Type == "leping.reward" {
						chosen = o
						break
					}
				}
				in.Kind = "player_action"
				in.Action = &api.PlayerAction{SeatID: s.Seats[seat], DecisionID: s.id("decision"), ActionID: chosen.ID, Parameters: chosen.Parameters}
			case "settlement":
				in.Kind = "continue"
				in.ContinueID = s.id("continue")
			case "entropy":
				in.Kind = "entropy"
				in.Entropy = &api.Entropy{RequestID: s.id("entropy"), Material: bytes.Repeat([]byte{seed + byte(s.Hand)}, 32)}
			}
			tr, err := e.Handle(s, in)
			if err != nil {
				t.Fatalf("seed=%d step=%d phase=%s: %v", seed, step, s.Phase, err)
			}
			s = tr.NextState.(*state)
		}
		if s.Hand < 4 {
			t.Fatalf("seed %d did not progress", seed)
		}
	}
}

func TestPaymentCapConfigurationAndBinding(t *testing.T) {
	e, _, r := start(t, 16, 2)
	defaults, err := e.Normalize(nil)
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := e.Normalize([]byte(`{"payment_cap":40,"hands":16}`))
	if err != nil || !reflect.DeepEqual(defaults, explicit) {
		t.Fatal("default cap not canonical", err)
	}
	if string(defaults.Config) != `{"hands":16,"payment_cap":40}` {
		t.Fatal(string(defaults.Config))
	}
	for _, raw := range []string{`{"payment_cap":0}`, `{"payment_cap":-1}`, `{"payment_cap":10001}`, `{"payment_cap":null}`, `{"payment_cap":2.5}`, `{"payment_cap":"80"}`} {
		if _, err := e.Normalize([]byte(raw)); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	spec, err := e.Normalize([]byte(`{"payment_cap":80}`))
	if err != nil || spec.ConfigHash == defaults.ConfigHash || spec.MatchKey == defaults.MatchKey {
		t.Fatal("cap not bound to matchmaking", err)
	}
	r.Rules = spec
	tr, err := e.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	s := tr.NextState.(*state)
	if s.PaymentCap != 80 {
		t.Fatal("cap not persisted")
	}
	blob, err := e.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := e.Decode(blob)
	if err != nil || decoded.(*state).PaymentCap != 80 {
		t.Fatal("cap lost on decode", err)
	}
	obs, err := e.Observe(s, api.Viewer{Public: true})
	if err != nil {
		t.Fatal(err)
	}
	var pub struct {
		Cap int `json:"payment_cap"`
	}
	if err := json.Unmarshal(obs.Public, &pub); err != nil || pub.Cap != 80 {
		t.Fatal("cap not visible", err)
	}
	n, err := clone(s)
	if err != nil {
		t.Fatal(err)
	}
	n.PaymentCap = 40
	n.Revision++
	previous, err := e.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	event, err := json.Marshal(checkpoint{Previous: previous.Digest, State: data})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Reduce(s, api.Event{Type: "leping.checkpoint", Version: schema, Data: event}); err == nil {
		t.Fatal("mid-session cap change accepted")
	}
}
