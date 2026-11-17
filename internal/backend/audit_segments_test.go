package backend

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
)

func TestSegmentedAuditAcrossActualGames(t *testing.T) {
	riichi, rs := auditBenchmarkSamples(t, "participants")
	leping, ls := lepingBenchmarkSamples(t, "participants")
	for _, game := range []struct {
		engine  api.Engine
		samples []*Session
	}{{riichi, rs}, {leping, ls}} {
		t.Run(game.engine.Describe().EngineID, func(t *testing.T) {
			sample := game.samples[len(game.samples)-2]
			baseline, err := New(&memory.Store{}, game.engine)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := baseline.auditSession(sample); err != nil {
				t.Fatal(err)
			}
			// Each attack starts from the same independently verified immutable evidence.
			trusted, ok := baseline.audits.Load(sample.ID)
			if !ok {
				t.Fatal("verified baseline missing")
			}
			warm := func(t *testing.T) (*Host, *Session) {
				t.Helper()
				h, err := New(&memory.Store{}, game.engine)
				if err != nil {
					t.Fatal(err)
				}
				s, err := cloneAuditValue(*sample)
				if err != nil {
					t.Fatal(err)
				}
				h.audits.Store(s.ID, trusted)
				report, err := h.auditSession(&s)
				if err != nil || report.HistoryScope != "session" || report.CheckedFromRevision != 1 {
					t.Fatal("full baseline", report, err)
				}
				live, err := h.auditLiveSession(&s)
				if err != nil || live.HistoryScope != "current_segment" || live.CheckedFromRevision <= 1 || live.CheckedFromRevision > s.Revision || live.RecordDigest != report.RecordDigest {
					t.Fatal("no trusted segment boundary", live, err)
				}
				return h, &s
			}
			t.Run("old_history_deferred_until_full_audit", func(t *testing.T) {
				h, s := warm(t)
				original := copyPersisted(s.History[0])
				s.History[0].Events[0].Data[0] ^= 1
				if _, err := h.auditLiveSession(s); err != nil {
					t.Fatal("sealed history checked early", err)
				}
				if _, err := h.auditSession(s); code(err) != "CORRUPT_STATE" {
					t.Fatal("full audit ignored old mutation", err)
				}
				if _, err := h.auditLiveSession(s); code(err) != "CORRUPT_STATE" {
					t.Fatal("known corruption was bypassed by a live check", err)
				}
				cold, err := New(&memory.Store{}, game.engine)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = cold.auditLiveSession(s); code(err) != "CORRUPT_STATE" {
					t.Fatal("cold audit trusted unverified boundary", err)
				}
				s.History[0] = original
				if report, err := h.auditLiveSession(s); err != nil || report.HistoryScope != "session" {
					t.Fatal("restoring original evidence did not pass a full check", report, err)
				}
			})
			for _, kind := range []string{"tail", "fake_boundary", "balance", "material", "binding", "service", "rollback", "truncate"} {
				t.Run(kind, func(t *testing.T) {
					h, s := warm(t)
					switch kind {
					case "tail":
						s.History[len(s.History)-1].Events[0].Data[0] ^= 1
					case "fake_boundary":
						s.History[len(s.History)-1].Lifecycle = append(s.History[len(s.History)-1].Lifecycle, api.Lifecycle{Kind: "hand_ended"})
					case "balance":
						a := s.Accounts["0"]
						a.Balance++
						s.Accounts["0"] = a
					case "material":
						s.Deals[0].Seed[0] ^= 1
					case "binding":
						s.Binding.Rules.ConfigHash = "forged"
					case "service":
						s.ServiceEvents = append(s.ServiceEvents, ServiceEvent{Kind: "paused", Revision: s.Revision, Reason: "forged"})
					case "rollback":
						s.History = s.History[:len(s.History)-1]
						s.Revision--
					case "truncate":
						s.History = s.History[1:]
					}
					if _, err := h.auditLiveSession(s); code(err) != "CORRUPT_STATE" {
						t.Fatal("online mutation accepted", kind, err)
					}
				})
			}
			t.Run("next_hand_end_cannot_seal_changed_prefix", func(t *testing.T) {
				h, s := warm(t)
				s.History[0].Digest = "old-mutation"
				full := game.samples[len(game.samples)-1]
				for s.Revision < full.Revision {
					record := full.History[s.Revision]
					var err error
					s, err = recordedAuditStep(t, h, s, full)
					if closesAuditSegment(record) {
						if code(err) != "CORRUPT_STATE" {
							t.Fatal("closed a hand over altered sealed history", err)
						}
						value, ok := h.audits.Load(s.ID)
						if !ok || value.(auditEntry).report.Revision >= s.Revision {
							t.Fatal("failed seal advanced trust")
						}
						return
					}
					if err != nil {
						t.Fatal("current hand failed before seal", err)
					}

					if _, err = h.auditLiveSession(s); err != nil {
						t.Fatal("candidate promotion", err)
					}
				}
				t.Fatal("no subsequent hand end")
			})
			t.Run("signed_checkpoint_retains_original_history_anchor", func(t *testing.T) {
				h, s := warm(t)
				key := bytes.Repeat([]byte{7}, 32)
				if err := WithAuditCheckpointKey(key)(h); err != nil {
					t.Fatal(err)
				}
				s.History[0].Digest = "mutated"
				report, err := h.checkpointReport(s)
				if err != nil {
					t.Fatal(err)
				}
				if err = h.sealCheckpoint(s, report.RecordDigest); err != nil {
					t.Fatal(err)
				}
				cold, err := New(&memory.Store{}, game.engine)
				if err != nil {
					t.Fatal(err)
				}
				if err = WithAuditCheckpointKey(key)(cold); err != nil {
					t.Fatal(err)
				}
				if _, err = cold.auditSession(s); code(err) != "CORRUPT_STATE" {
					t.Fatal("signing laundered old mutation", err)
				}
			})
			t.Run("terminal_and_cancelled_require_full_history", func(t *testing.T) {
				h, s := warm(t)
				s.History[0].Digest = "mutated"
				s.service("cancelled", "test")
				if _, err := h.auditLiveSession(s); code(err) != "CORRUPT_STATE" {
					t.Fatal("cancelled audit skipped old history", err)
				}
				ended := copyPersisted(game.samples[len(game.samples)-1])
				terminal, err := New(&memory.Store{}, game.engine)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := terminal.auditSession(ended); err != nil {
					t.Fatal("terminal baseline", err)
				}
				ended.History[0].Digest = "mutated"
				if _, err := terminal.auditLiveSession(ended); code(err) != "CORRUPT_STATE" {
					t.Fatal("terminal audit skipped old history", err)
				}
			})
		})
	}
}

func TestSegmentedAuditPublicSnapshotAndFullEndpoints(t *testing.T) {
	engine, samples := auditBenchmarkSamples(t, "participants")
	sample := copyPersisted(samples[len(samples)-2])
	store := &memory.Store{}
	h, err := New(store, engine)
	if err != nil {
		t.Fatal(err)
	}
	created := h.Do(ctx, "user-0", Request{Protocol: "v1.0.0", ID: "room", Type: "room.create", Engine: "riichi"})
	mustOK(t, created)
	var room Room
	if err = json.Unmarshal(created.Data, &room); err != nil {
		t.Fatal(err)
	}
	base, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sample.RoomID = room.ID
	data.Rooms[room.ID].SessionID = sample.ID
	data.Rooms[room.ID].Status = "running"
	data.Rooms[room.ID].Members = sample.Members
	data.Sessions[sample.ID] = sample
	if err = h.save(ctx, base, data); err != nil {
		t.Fatal(err)
	}
	if err = h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := h.Snapshot(ctx, "user-0")
	if err != nil || len(before.Views) != 1 || before.Views[0].Audit.HistoryScope != "current_segment" {
		t.Fatal("snapshot scope", before, err)
	}
	_, data, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data.Sessions[sample.ID].History[0].Digest = "tampered"
	injectSession(h, data.Sessions[sample.ID])
	after, err := h.Snapshot(ctx, "user-0")
	if err != nil || after.Views[0].Audit.RecordDigest != before.Views[0].Audit.RecordDigest {
		t.Fatal("live scope changed sealed anchor", err)
	}
	if _, err = h.Audit(ctx, "user-0", sample.ID, nil); code(err) != "CORRUPT_STATE" {
		t.Fatal("explicit audit was not full", err)
	}
	if _, err = h.Records(ctx, "user-0"); code(err) != "CORRUPT_STATE" {
		t.Fatal("records skipped full audit", err)
	}
	cold, err := New(h.store, engine)
	if err != nil {
		t.Fatal(err)
	}
	if err = cold.Recover(ctx); code(err) != "CORRUPT_STATE" {
		t.Fatal("recovery skipped altered history", err)
	}
}

func BenchmarkAuditSegments(b *testing.B) {
	riichi, rs := auditBenchmarkSamples(b, "participants")
	leping, ls := lepingBenchmarkSamples(b, "participants")
	for _, game := range []struct {
		engine api.Engine
		sample *Session
	}{{riichi, rs[len(rs)-2]}, {leping, ls[len(ls)-2]}} {
		b.Run(game.engine.Describe().EngineID, func(b *testing.B) {
			h, err := New(&memory.Store{}, game.engine)
			if err != nil {
				b.Fatal(err)
			}
			if _, err = h.auditSession(game.sample); err != nil {
				b.Fatal(err)
			}
			report, err := h.auditLiveSession(game.sample)
			if err != nil || report.HistoryScope != "current_segment" {
				b.Fatal(report, err)
			}
			for _, live := range []bool{false, true} {
				name := "session"
				if live {
					name = "current_segment"
				}
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					for range b.N {
						if _, err := h.auditSessionScope(game.sample, live); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

// Replay fixture inputs through the real host; callers decide whether to persist/promote the candidate.
func recordedAuditStep(t *testing.T, h *Host, s, full *Session) (*Session, error) {
	t.Helper()
	record := full.History[s.Revision]
	if record.Input == nil {
		t.Fatal("missing recorded input")
	}
	in := *record.Input
	if in.Entropy != nil {
		for _, deal := range full.Deals {
			if deal.Commitment.Context.RequestID == in.Entropy.RequestID {
				s.Deals = append(s.Deals, copyPersisted(deal))
				s.PendingDeal = deal.Commitment.Context.HandID
			}
		}
	}
	if err := h.handle(s, in, time.Unix(1000, 0)); err != nil {
		return s, err
	}
	if in.Entropy != nil {
		s.SeenEntropy[in.Entropy.RequestID] = true
	}
	persisted, err := cloneAuditValue(*s)
	return &persisted, err
}

func TestSegmentBoundaryCommitFailureAndIntermission(t *testing.T) {
	engine, samples := auditBenchmarkSamples(t, "participants")
	sample := copyPersisted(samples[len(samples)-2])
	full := samples[len(samples)-1]
	store := &prepareStore{}
	h, err := New(store, engine)
	if err != nil {
		t.Fatal(err)
	}
	base, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data.Sessions[sample.ID] = sample
	data.Rooms[sample.RoomID] = &Room{ID: sample.RoomID, Host: sample.Members[0].User, Kind: RoomMatch, Status: "waiting", Binding: sample.Binding, VerificationPolicy: "participants"}
	if err = h.save(ctx, base, data); err != nil {
		t.Fatal(err)
	}
	if _, err = h.auditSession(sample); err != nil {
		t.Fatal(err)
	}
	var sealed uint64
	checkedGap := false
	for sample.Revision < full.Revision {
		base, data, err = h.load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		before := copyPersisted(data.Sessions[sample.ID])
		record := full.History[before.Revision]
		sample, err = recordedAuditStep(t, h, data.Sessions[sample.ID], full)
		if err != nil {
			t.Fatal(err)
		}
		data.Sessions[sample.ID] = sample
		if closesAuditSegment(record) && sealed == 0 {
			store.failAtRevision = sample.Revision
			if err = h.save(ctx, base, data); err == nil {
				t.Fatal("injected boundary commit succeeded")
			}
			value, ok := h.audits.Load(sample.ID)
			if !ok || value.(auditEntry).report.Revision != before.Revision {
				t.Fatal("failed boundary advanced committed trust")
			}
			if _, err = h.auditLiveSession(before); err != nil {
				t.Fatal("failed candidate poisoned old snapshot", err)
			}
			store.failAtRevision = 0
			sample, err = recordedAuditStep(t, h, before, full)
			if err != nil {
				t.Fatal("retry rejected", err)
			}
			data.Sessions[sample.ID] = sample
			sealed = sample.Revision
		}
		if err = h.save(ctx, base, data); err != nil {
			t.Fatal(err)
		}
		report, err := h.auditLiveSession(sample)
		if err != nil {
			t.Fatal(err)
		}
		if sealed == 0 {
			continue
		}
		if closesAuditSegment(record) {
			if report.HistoryScope != "session" {
				t.Fatal("closing commit not fully verified")
			}
			continue
		}
		if report.HistoryScope != "current_segment" || report.CheckedFromRevision != sealed+1 {
			t.Fatal("intermission lost its segment", report)
		}
		if record.Input.Kind == "continue" {
			changed := copyPersisted(sample)
			changed.History[len(changed.History)-1].Digest = "changed-intermission"
			if _, err = h.auditLiveSession(changed); code(err) != "CORRUPT_STATE" {
				t.Fatal("intermission mutation skipped", err)
			}
			if _, err = h.auditLiveSession(sample); err != nil {
				t.Fatal(err)
			}
			checkedGap = true
		}
		for _, change := range record.Lifecycle {
			if change.Kind == "hand_started" {
				if !checkedGap {
					t.Fatal("no intermission was verified")
				}
				if _, err = h.auditSession(sample); err != nil {
					t.Fatal("retry duplicated evidence or balances", err)
				}
				return
			}
		}
	}
	t.Fatal("no next hand")
}
