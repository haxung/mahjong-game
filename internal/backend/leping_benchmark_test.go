package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	bot "mahjong/internal/bot/leping"
	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
	"mahjong/rules/leping"
)

func lepingBenchmarkSamples(b testing.TB, policy string) (*leping.Engine, []*Session) {
	b.Helper()
	engine, err := leping.NewEngine(leping.ImplementationDigest)
	if err != nil {
		b.Fatal(err)
	}
	host, err := New(&memory.Store{}, engine)
	if err != nil {
		b.Fatal(err)
	}
	rules, err := engine.Normalize(json.RawMessage(`{"hands":24}`))
	if err != nil {
		b.Fatal(err)
	}
	start := api.StartRequest{SessionID: "leping-performance", HandID: "leping-performance/hand/1", Seats: []api.SeatID{"0", "1", "2", "3"}, Rules: rules, Initialization: json.RawMessage(`{}`)}
	s := &Session{ID: start.SessionID, RoomID: "benchmark-room", Binding: api.Binding{Descriptor: engine.Describe(), Rules: rules}, Start: start, Status: "running", VerificationPolicy: policy, Accounts: map[string]api.Account{}, Batches: map[string]bool{}, SeenDecisions: map[string]bool{}, SeenEntropy: map[string]bool{}, SeenContinue: map[string]bool{}}
	for _, seat := range start.Seats {
		s.Members = append(s.Members, Member{User: "user-" + string(seat), Seat: seat, Ready: true})
	}
	prepare := func(hand, request string) {
		seed := bytes.Repeat([]byte{byte(len(s.Deals))}, 32)
		salt := bytes.Repeat([]byte{9}, 32)
		commitContext := fairness.Context{SessionID: s.ID, HandID: hand, RequestID: request, PreviousRevision: s.Revision, Binding: s.Binding, Seats: start.Seats, InitializationDigest: digest(start.Initialization), Policy: s.VerificationPolicy}
		material, err := fairness.New(commitContext, seed, salt)
		if err != nil {
			b.Fatal(err)
		}
		s.Deals = append(s.Deals, material)
		s.PendingDeal = hand
	}
	prepare(start.HandID, "start")
	s.Start.RandomMaterial = bytes.Clone(s.Deals[0].Seed)
	transition, err := engine.Start(s.Start)
	if err != nil {
		b.Fatal(err)
	}
	now := time.Unix(1000, 0)
	if err = host.apply(engine, s, transition, nil, now); err != nil {
		b.Fatal(err)
	}
	var samples []*Session
	capture := func() {
		data, err := json.Marshal(s)
		if err != nil {
			b.Fatal(err)
		}
		var frozen Session
		if err = json.Unmarshal(data, &frozen); err != nil {
			b.Fatal(err)
		}
		samples = append(samples, &frozen)
	}
	capture()
	for s.Status != "ended" && s.Revision < 4000 {
		in := api.Input{ID: fmt.Sprintf("benchmark-%d", s.Revision), ExpectedRevision: s.Revision}
		if request := s.Runtime.Entropy; request != nil {
			prepare(request.HandID, request.ID)
			material := s.pendingMaterial()
			in.Kind = "entropy"
			in.Entropy = &api.Entropy{RequestID: request.ID, Material: bytes.Clone(material.Seed)}
		} else if len(s.Timers) == 1 {
			timer := s.Timers[0]
			if timer.Kind == "continue" {
				in.Kind = "continue"
				in.ContinueID = timer.ID
			} else {
				in.Kind = "timeout"
				in.Timeout = &api.Timeout{DecisionID: timer.ID, Generation: timer.Generation}
			}
		} else {
			b.Fatal("no deterministic benchmark input")
		}
		next, err := engine.Handle(transition.NextState, in)
		if err != nil {
			b.Fatal(err)
		}
		now = now.Add(time.Second)
		if err = host.apply(engine, s, next, &in, now); err != nil {
			b.Fatal(err)
		}
		if in.Entropy != nil {
			s.SeenEntropy[in.Entropy.RequestID] = true
		}
		transition = next
		if s.Revision == 250 || s.Revision == 1000 {
			capture()
		}
	}
	if s.Status != "ended" {
		b.Fatal("benchmark game did not end")
	}
	capture()
	return engine, samples
}

// BenchmarkLepingPipeline separates current-engine work from history-sized host work.
// Deterministic timeout fixtures have no wall-clock waits, browser, or database I/O.
func BenchmarkLepingPipeline(b *testing.B) {
	engine, samples := lepingBenchmarkSamples(b, "never")
	for _, sample := range samples {
		b.Run(fmt.Sprintf("revision_%d", sample.Revision), func(b *testing.B) {
			state, err := engine.Decode(sample.Blob)
			if err != nil {
				b.Fatal(err)
			}
			store := &memory.Store{}
			host, err := New(store, engine)
			if err != nil {
				b.Fatal(err)
			}
			host.now = func() time.Time { return time.Unix(1000, 0) }
			created := host.Do(context.Background(), "user-0", Request{Protocol: "v1.0.0", ID: "fixture", Type: "room.create", Engine: "leping", Config: json.RawMessage(`{"hands":24}`)})
			if created.Code != "OK" {
				b.Fatal(created.Code)
			}
			base, data, err := host.load(context.Background())
			if err != nil {
				b.Fatal(err)
			}
			var room *Room
			for _, value := range data.Rooms {
				room = value
			}
			room.Status = "running"
			room.SessionID = sample.ID
			room.Members = sample.Members
			sample.RoomID = room.ID
			data.Sessions[sample.ID] = sample
			syncContinuation(room, sample, host.now())
			if err := host.save(context.Background(), base, data); err != nil {
				b.Fatal(err)
			}
			records, err := store.Read(context.Background(), storage.Query{Scope: storage.SessionScope, SessionID: sample.ID})
			if err != nil {
				b.Fatal(err)
			}
			total := 0
			for _, record := range records.Sessions {
				encoded, _ := json.Marshal(record)
				total += len(encoded)
			}
			// Prime validation independently; timed cache hits still compare actual evidence.
			if _, err := host.auditSession(sample); err != nil {
				b.Fatal(err)
			}
			measure := func(name string, run func() error) {
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for range b.N {
						if err := run(); err != nil {
							b.Fatal(err)
						}
					}
					b.ReportMetric(float64(total), "record-bytes")
				})
			}
			measure("engine_observe", func() error { _, err := engine.Observe(state, api.Viewer{SeatID: "0"}); return err })
			measure("engine_decode", func() error { _, err := engine.Decode(sample.Blob); return err })
			measure("engine_encode", func() error { _, err := engine.Encode(state); return err })
			if sample.Runtime.Entropy == nil && sample.Status == "running" && len(sample.Timers) == 1 {
				timer := sample.Timers[0]
				input := api.Input{ID: "performance-input", ExpectedRevision: sample.Revision, Kind: "timeout", Timeout: &api.Timeout{DecisionID: timer.ID, Generation: timer.Generation}}
				if timer.Kind == "continue" {
					input.Kind = "continue"
					input.Timeout = nil
					input.ContinueID = timer.ID
				}
				measure("engine_handle", func() error { _, err := engine.Handle(state, input); return err })
			}
			for _, seat := range sample.Start.Seats {
				observation, err := engine.Observe(state, api.Viewer{SeatID: seat})
				if err != nil {
					b.Fatal(err)
				}
				if len(observation.Actions) == 0 {
					continue
				}
				measure("bot_choose", func() error { _, err := (bot.Policy{}).Choose(context.Background(), seat, observation); return err })
				break
			}
			measure("room_context_head", func() error {
				_, err := store.Read(context.Background(), storage.Query{Scope: storage.RoomScope, RoomID: sample.RoomID, HeadOnly: true})
				return err
			})
			measure("session_read", func() error {
				_, err := store.Read(context.Background(), storage.Query{Scope: storage.SessionScope, SessionID: sample.ID})
				return err
			})
			measure("current_head_encode", func() error { _, err := json.Marshal(storage.SessionHead((*storage.Session)(sample))); return err })
			measure("audit_warm", func() error { _, err := host.auditSession(sample); return err })
			measure("host_snapshot", func() error { _, err := host.Snapshot(context.Background(), "user-0"); return err })
			measure("host_tick_idle", func() error { return host.Tick(context.Background()) })
		})
	}
}

// BenchmarkLepingEngineMatch runs all 24 hands without host, waits, Observe, or AI.
func BenchmarkLepingEngineMatch(b *testing.B) {
	engine, err := leping.NewEngine(leping.ImplementationDigest)
	if err != nil {
		b.Fatal(err)
	}
	rules, err := engine.Normalize(json.RawMessage(`{"hands":24}`))
	if err != nil {
		b.Fatal(err)
	}
	start := api.StartRequest{SessionID: "leping-performance", HandID: "leping-performance/hand/1", Seats: []api.SeatID{"0", "1", "2", "3"}, Rules: rules, Initialization: json.RawMessage(`{}`), RandomMaterial: make([]byte, 32)}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		transition, err := engine.Start(start)
		if err != nil {
			b.Fatal(err)
		}
		deals, steps := 1, 1
		for steps < 5000 {
			runtime := transition.Runtime
			input := api.Input{ID: fmt.Sprintf("performance-%d", steps), ExpectedRevision: transition.NextRevision}
			switch {
			case runtime.Entropy != nil:
				input.Kind = "entropy"
				input.Entropy = &api.Entropy{RequestID: runtime.Entropy.ID, Material: bytes.Repeat([]byte{byte(deals)}, 32)}
				deals++
			case runtime.Continue != nil:
				input.Kind = "continue"
				input.ContinueID = runtime.Continue.ID
			case len(runtime.Decisions) == 1:
				input.Kind = "timeout"
				input.Timeout = &api.Timeout{DecisionID: runtime.Decisions[0].ID, Generation: transition.NextRevision}
			default:
				goto completed
			}
			transition, err = engine.Handle(transition.NextState, input)
			if err != nil {
				b.Fatal(err)
			}
			steps++
		}
	completed:
		observation, err := engine.Observe(transition.NextState, api.Viewer{Public: true})
		if err != nil {
			b.Fatal(err)
		}
		var public struct {
			Phase string `json:"phase"`
			Hand  int    `json:"hand_number"`
		}
		if err := json.Unmarshal(observation.Public, &public); err != nil {
			b.Fatal(err)
		}
		if public.Phase != "ended" || public.Hand != 24 || deals != 24 {
			b.Fatal("incomplete match", public, deals, steps)
		}
		b.ReportMetric(float64(steps), "steps/op")
	}
}
