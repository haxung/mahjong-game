package backend

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"mahjong/internal/testengine"

	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
)

func TestReviewHandBoundariesAndAccounting(t *testing.T) {
	first := &api.Progress{HandID: "first", RoundLabel: "东1局", Details: json.RawMessage(`{"honba":0}`)}
	second := &api.Progress{HandID: "second", RoundLabel: "东1局", Details: json.RawMessage(`{"honba":1}`)}
	s := &Session{Status: "cancelled", History: []Commit{
		{Lifecycle: []api.Lifecycle{{Kind: "hand_started", Progress: first}}},
		{Ledger: []api.LedgerBatch{{Transfers: []api.Transfer{{From: "0", To: "pool", Amount: 1000}}}}},
		{Lifecycle: []api.Lifecycle{{Kind: "hand_ended", Progress: first, Result: json.RawMessage(`{"reason":"ron"}`)}}, Ledger: []api.LedgerBatch{{Transfers: []api.Transfer{{From: "1", To: "0", Amount: 3900}}}}},
		{}, {},
		{Lifecycle: []api.Lifecycle{{Kind: "hand_started", Progress: second}}},
		{},
	}}
	hands, err := reviewHandIndex(s)
	if err != nil || len(hands) != 2 {
		t.Fatal(hands, err)
	}
	if hands[0].StartStep != 0 || hands[0].EndStep != 2 || hands[0].Steps != 3 || hands[0].Status != "completed" || hands[0].Changes["0"] != 2900 || hands[0].Changes["1"] != -3900 || hands[0].Changes["pool"] != 1000 {
		t.Fatal(hands[0])
	}
	if hands[1].StartStep != 5 || hands[1].EndStep != 6 || hands[1].Steps != 2 || hands[1].Status != "interrupted" || len(hands[1].Result) != 0 {
		t.Fatal(hands[1])
	}
	for _, status := range []string{"running", "paused", "ended"} {
		s.Status = status
		got, err := reviewHandIndex(s)
		if status == "ended" {
			if code(err) != "CORRUPT_STATE" {
				t.Fatal(err)
			}
			continue
		}
		want := "in_progress"
		if status == "paused" {
			want = "paused"
		}
		if err != nil || got[1].Status != want {
			t.Fatal(got, err)
		}
	}
}

func TestReviewHandCatalogAuthorizationAndIdentity(t *testing.T) {
	h, rid, sid := reviewSynthetic(t, "participants")
	if _, err := h.ReviewHands(ctx, "eve", sid); code(err) != "FORBIDDEN" {
		t.Fatal(err)
	}
	catalog, err := h.ReviewHands(ctx, "alice", sid)
	if err != nil || catalog.ReviewAvailable || len(catalog.Hands) != 1 || catalog.Hands[0].Status != "in_progress" {
		t.Fatal(catalog, err)
	}
	finishSynthetic(t, h, rid, sid)
	for _, row := range []struct{ id, code string }{{"", "INVALID_PARAMETERS"}, {"foreign/hand/1", "NOT_FOUND"}} {
		if _, err := h.Review(ctx, "alice", sid, row.id, "all", 0, 1); code(err) != row.code {
			t.Fatal(row, err)
		}
	}
}

func BenchmarkHandReview(b *testing.B) {
	riichi, rs := auditBenchmarkSamples(b, "participants")
	leping, ls := lepingBenchmarkSamples(b, "participants")
	for _, row := range []struct {
		engine api.Engine
		sample *Session
	}{{riichi, rs[len(rs)-1]}, {leping, ls[len(ls)-1]}} {
		b.Run(row.engine.Describe().EngineID, func(b *testing.B) {
			h := storeReviewSample(b, &memory.Store{}, row.engine, row.sample)
			catalog, err := h.ReviewHands(ctx, "user-0", row.sample.ID)
			if err != nil {
				b.Fatal(err)
			}
			last := catalog.Hands[len(catalog.Hands)-1]
			for _, kind := range []string{"catalog_warm", "catalog_cold", "last_page"} {
				b.Run(fmt.Sprintf("%s_%d_steps", kind, len(row.sample.History)), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for range b.N {
						if kind == "catalog_cold" {
							h.audits.Clear()
							h.auditCandidates.Clear()
						}
						if kind == "last_page" {
							_, err = h.Review(ctx, "user-0", row.sample.ID, last.HandID, "all", max(0, last.Steps-32), 32)
						} else {
							_, err = h.ReviewHands(ctx, "user-0", row.sample.ID)
						}
						if err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

func TestHistoricalReviewDoesNotLockNewGameInSameRoom(t *testing.T) {
	e := &stalledEngine{Engine: &testengine.Engine{ID: "historical-review"}, entered: make(chan struct{}), resume: make(chan struct{})}
	h, rid, old := setup(t, e, &memory.Store{})
	finishSynthetic(t, h, rid, old)
	continueAll(t, h, rid, old)
	mustOK(t, command(h, "alice", "room.ready", rid))
	mustOK(t, command(h, "bob", "room.ready", rid))
	mustOK(t, command(h, "alice", "room.start", rid))
	_, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	current := data.Rooms[rid].SessionID
	e.session = old
	h.audits.Delete(old)
	h.auditCandidates.Delete(old)
	done := make(chan error, 1)
	go func() { _, err := h.ReviewHands(ctx, "alice", old); done <- err }()
	t.Cleanup(func() {
		select {
		case <-e.resume:
		default:
			close(e.resume)
		}
	})
	select {
	case <-e.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("cold historical audit did not enter engine")
	}
	played := make(chan Response, 1)
	go func() { played <- action(h, "alice", rid, current, "d0", id()) }()
	select {
	case out := <-played:
		mustOK(t, out)
	case <-time.After(3 * time.Second):
		t.Fatal("historical audit blocked new game in same room")
	}
	close(e.resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
