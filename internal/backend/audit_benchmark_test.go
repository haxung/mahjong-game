package backend

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
	"mahjong/rules/riichi"
)

func auditBenchmarkSamples(b testing.TB, policy string) (*riichi.Engine, []*Session) {
	b.Helper()
	engine, err := riichi.NewEngine(riichi.ImplementationDigest)
	if err != nil {
		b.Fatal(err)
	}
	host, err := New(&memory.Store{}, engine)
	if err != nil {
		b.Fatal(err)
	}
	rules, err := engine.Normalize(nil)
	if err != nil {
		b.Fatal(err)
	}
	start := api.StartRequest{SessionID: "audit-benchmark", HandID: "audit-benchmark/hand/1", Seats: []api.SeatID{"0", "1", "2", "3"}, Rules: rules, Initialization: json.RawMessage(`{}`)}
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
		if s.Revision == 100 || s.Revision == 500 {
			capture()
		}
	}
	if s.Status != "ended" {
		b.Fatal("benchmark game did not end")
	}
	capture()
	return engine, samples
}

// BenchmarkAudit measures audit CPU/allocation cost on persisted-shape riichi
// sessions. Setup, storage reads, network, and room-lock contention are excluded.
func BenchmarkAudit(b *testing.B) {
	engine, samples := auditBenchmarkSamples(b, "never")
	for _, sample := range samples {
		b.Run(fmt.Sprintf("revision_%d", sample.Revision), func(b *testing.B) {
			for _, cold := range []bool{false, true} {
				name := "warm"
				if cold {
					name = "cold"
				}
				b.Run(name, func(b *testing.B) {
					host, err := New(&memory.Store{}, engine)
					if err != nil {
						b.Fatal(err)
					}
					if _, err = host.auditSession(sample); err != nil {
						b.Fatal(err)
					}
					b.ReportAllocs()
					b.ReportMetric(float64(len(sample.History)), "steps")
					b.ResetTimer()
					for range b.N {
						if cold {
							host.audits.Clear()
							host.auditCandidates.Clear()
						}
						if _, err = host.auditSession(sample); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

// BenchmarkAuditIncrement separates the per-command certificate construction
// and the next persisted read's promotion from an unchanged-view cache hit.
func BenchmarkAuditIncrement(b *testing.B) {
	engine, samples := auditBenchmarkSamples(b, "never")
	for _, sample := range samples {
		if sample.Revision == 1 {
			continue
		}
		full, err := newAuditEntry(sample, nil)
		if err != nil {
			b.Fatal(err)
		}
		parent := full
		parent.tip = full.tip.previous
		parent.report.Revision--
		parent.report.RecordDigest = parent.tip.digest
		b.Run(fmt.Sprintf("revision_%d/append", sample.Revision), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				entry, err := newAuditEntry(sample, &parent)
				if err != nil || entry.report != full.report {
					b.Fatal("incremental certificate mismatch", err)
				}
			}
		})
		b.Run(fmt.Sprintf("revision_%d/promote", sample.Revision), func(b *testing.B) {
			host, err := New(&memory.Store{}, engine)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				host.audits.Store(sample.ID, parent)
				host.auditCandidates.Store(sample.ID, full)
				report, err := host.auditSession(sample)
				if err != nil || report != full.report {
					b.Fatal("promotion mismatch", err)
				}
			}
		})
	}
}

// BenchmarkAuditCheckpoint includes chain reconstruction and signature checking,
// but excludes storage reads just like BenchmarkAudit's cold replay measurement.
func BenchmarkAuditCheckpoint(b *testing.B) {
	engine, samples := auditBenchmarkSamples(b, "never")
	for _, sample := range samples {
		host, err := New(&memory.Store{}, engine)
		if err != nil {
			b.Fatal(err)
		}
		if err := WithAuditCheckpointKey([]byte("benchmark-key-32-bytes-long-00000"))(host); err != nil {
			b.Fatal(err)
		}
		entry, err := newAuditEntry(sample, nil)
		if err != nil {
			b.Fatal(err)
		}
		if err := host.sealCheckpoint(sample, entry.report.RecordDigest); err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("revision_%d/restore", sample.Revision), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				host.audits.Clear()
				host.auditCandidates.Clear()
				if _, err := host.auditSession(sample); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("revision_%d/prepare", sample.Revision), func(b *testing.B) {
			host.audits.Store(sample.ID, entry)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				report, err := host.checkpointReport(sample)
				if err != nil {
					b.Fatal(err)
				}
				if err := host.sealCheckpoint(sample, report.RecordDigest); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("revision_%d/seal", sample.Revision), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if err := host.sealCheckpoint(sample, entry.report.RecordDigest); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
