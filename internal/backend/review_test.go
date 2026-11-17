package backend

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/sqlite"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
)

func reviewSynthetic(t *testing.T, policy string) (*Host, string, string) {
	t.Helper()
	h, err := New(&memory.Store{}, &testengine.Engine{ID: "review"})
	if err != nil {
		t.Fatal(err)
	}
	created := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "review", VerificationPolicy: policy})
	mustOK(t, created)
	var room Room
	if err = json.Unmarshal(created.Data, &room); err != nil {
		t.Fatal(err)
	}
	mustOK(t, command(h, "bob", "room.join", room.ID))
	for _, user := range []string{"alice", "bob"} {
		mustOK(t, command(h, user, "room.ready", room.ID))
	}
	mustOK(t, command(h, "alice", "room.start", room.ID))
	_, d, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return h, room.ID, d.Rooms[room.ID].SessionID
}
func TestReviewPrivacyAndPagination(t *testing.T) {
	for _, policy := range []string{"participants", "public", "never"} {
		t.Run(policy, func(t *testing.T) {
			h, rid, sid := reviewSynthetic(t, policy)
			if _, err := h.Review(ctx, "alice", sid, sid+"/hand/1", "all", 0, 1); code(err) != "REPLAY_NOT_AVAILABLE" {
				t.Fatal("live full replay", err)
			}
			if _, err := h.Review(ctx, "eve", sid, sid+"/hand/1", "all", 0, 1); code(err) != "FORBIDDEN" {
				t.Fatal("outsider", err)
			}
			own, err := h.Review(ctx, "alice", sid, sid+"/hand/1", "self", 0, 1)
			if err != nil || len(own.Frames) != 1 || len(own.Frames[0].Views) != 1 || own.Frames[0].Views[0].Seat != "0" {
				t.Fatal("self view", err)
			}
			finishSynthetic(t, h, rid, sid)
			page, err := h.Review(ctx, "alice", sid, sid+"/hand/1", "all", 0, 64)
			if err != nil || len(page.Frames) != page.Steps || len(page.Frames[0].Views) != 2 {
				t.Fatal("full views", err)
			}
			other, err := h.Review(ctx, "bob", sid, sid+"/hand/1", "all", 0, 1)
			if err != nil || len(other.Frames) != 1 || len(other.Frames[0].Views) != 2 {
				t.Fatal("other participant", err)
			}
			if policy == "never" {
				materials, err := h.Verification(ctx, "alice", sid)
				if code(err) != "FORBIDDEN" || len(materials.Materials) != 0 {
					t.Fatal("never materials", err)
				}
			}
			for _, frame := range page.Frames {
				for _, view := range frame.Views {
					var private struct {
						Seat string `json:"seat"`
					}
					if json.Unmarshal(view.Observation.Private, &private) != nil || private.Seat != string(view.Seat) || len(view.Observation.Actions) != 0 {
						t.Fatal("wrong seat or executable actions")
					}
				}
			}
			for _, bounds := range [][2]int{{-1, 1}, {page.Steps, 1}, {0, 0}, {0, 65}} {
				if _, err := h.Review(ctx, "alice", sid, sid+"/hand/1", "all", bounds[0], bounds[1]); code(err) != "INVALID_PARAMETERS" {
					t.Fatal("invalid page", bounds, err)
				}
			}
			last, err := h.Review(ctx, "alice", sid, sid+"/hand/1", "all", page.Steps-1, 64)
			if err != nil || len(last.Frames) != 1 || !reflect.DeepEqual(last.Frames[0], page.Frames[page.Steps-1]) {
				t.Fatal("last page", err)
			}
			records, err := h.Records(ctx, "alice")
			if err != nil || !records[0].ReviewAvailable {
				t.Fatal("record availability", err)
			}
			if _, err = h.Review(ctx, "eve", sid, sid+"/hand/1", "all", 0, 1); code(err) != "FORBIDDEN" {
				t.Fatal("public policy not public replay", err)
			}
		})
	}
}
func TestReviewCancelledAvailableToParticipants(t *testing.T) {
	for _, policy := range []string{"participants", "public", "never"} {
		t.Run(policy, func(t *testing.T) {
			h, rid, sid := reviewSynthetic(t, policy)
			mustOK(t, command(h, "alice", "room.dissolve", rid))
			mustOK(t, command(h, "bob", "room.dissolve", rid))
			for _, user := range []string{"alice", "bob"} {
				page, err := h.Review(ctx, user, sid, sid+"/hand/1", "all", 0, 1)
				if err != nil || len(page.Frames) != 1 || len(page.Frames[0].Views) != 2 {
					t.Fatal("cancelled full replay", user, err)
				}
				catalog, err := h.ReviewHands(ctx, user, sid)
				if err != nil || !catalog.ReviewAvailable {
					t.Fatal("cancelled catalog", user, err)
				}
				records, err := h.Records(ctx, user)
				if err != nil || len(records) != 1 || !records[0].ReviewAvailable {
					t.Fatal("cancelled record", user, err)
				}
			}
			if _, err := h.Review(ctx, "eve", sid, sid+"/hand/1", "all", 0, 1); code(err) != "FORBIDDEN" {
				t.Fatal("cancelled outsider", err)
			}
			expected := "VERIFICATION_NOT_AVAILABLE"
			if policy == "never" {
				expected = "FORBIDDEN"
			}
			if materials, err := h.Verification(ctx, "alice", sid); code(err) != expected || len(materials.Materials) != 0 {
				t.Fatal("cancellation must not expose random materials", err)
			}
		})
	}
}

func storeReviewSample(t testing.TB, store storage.Store, engine api.Engine, sample *Session, other ...api.Engine) *Host {
	t.Helper()
	h, err := New(store, append([]api.Engine{engine}, other...)...)
	if err != nil {
		t.Fatal(err)
	}
	response := h.Do(ctx, "user-0", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: engine.Describe().EngineID, Config: sample.Binding.Rules.Config})
	if response.Code != "OK" {
		t.Fatal(response)
	}
	var room Room
	if err = json.Unmarshal(response.Data, &room); err != nil {
		t.Fatal(err)
	}
	base, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sample.RoomID = room.ID
	data.Sessions[sample.ID] = sample
	delete(data.Rooms, room.ID)
	if err = h.save(ctx, base, data); err != nil {
		t.Fatal(err)
	}
	if err = h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	return h
}
func TestReviewActualCompletedGames(t *testing.T) {
	riichi, samples := auditBenchmarkSamples(t, "participants")
	leping, local := lepingBenchmarkSamples(t, "participants")
	for _, test := range []struct {
		engine api.Engine
		sample *Session
	}{{riichi, samples[len(samples)-1]}, {leping, local[len(local)-1]}} {
		t.Run(test.engine.Describe().EngineID, func(t *testing.T) {
			sample := test.sample
			h := storeReviewSample(t, &memory.Store{}, test.engine, sample)
			before := jsonBytes(sample)
			page, err := h.Review(ctx, "user-0", sample.ID, sample.Start.HandID, "all", 0, 2)
			if err != nil || len(page.Frames) != 2 || len(page.Frames[0].Views) != 4 {
				t.Fatal("real game review", err)
			}
			for _, frame := range page.Frames {
				for _, row := range frame.Views {
					var private struct {
						Hand  []int `json:"hand"`
						Drawn int   `json:"drawn"`
					}
					if json.Unmarshal(row.Observation.Private, &private) != nil || len(private.Hand) < 13 {
						t.Fatal("missing real opening hand", row.Seat)
					}
				}
			}
			wire := jsonBytes(page)
			for _, deal := range sample.Deals {
				if bytes.Contains(wire, []byte(base64.StdEncoding.EncodeToString(deal.Seed))) || bytes.Contains(wire, []byte(base64.StdEncoding.EncodeToString(deal.Salt))) {
					t.Fatal("entropy leaked")
				}
			}
			if !bytes.Equal(before, jsonBytes(sample)) {
				t.Fatal("review mutated original session")
			}
			catalog, err := h.ReviewHands(ctx, "user-0", sample.ID)
			if err != nil {
				t.Fatal(err)
			}
			for i, hand := range catalog.Hands {
				if hand.Status != "completed" || hand.Number != i+1 || hand.Steps != hand.EndStep-hand.StartStep+1 || i > 0 && hand.StartStep <= catalog.Hands[i-1].EndStep {
					t.Fatal("invalid hand boundary", hand)
				}
				tail, e := h.Review(ctx, "user-0", sample.ID, hand.HandID, "all", hand.Steps-1, 64)
				if e != nil || len(tail.Frames) != 1 || tail.Frames[0].SessionStep != hand.EndStep || tail.Frames[0].Revision != uint64(hand.EndStep+1) {
					t.Fatal("cross-hand page", e)
				}
			}
			t.Logf("%s: %d hands, %d steps", test.engine.Describe().EngineID, len(catalog.Hands), len(sample.History))
			final := catalog.Hands[len(catalog.Hands)-1]
			last, err := h.Review(ctx, "user-0", sample.ID, final.HandID, "all", final.Steps-1, 1)
			if err != nil || len(last.Frames) != 1 {
				t.Fatal("actual last step", err)
			}
		})
	}
}

// Optional deterministic fixture export uses a separate database for real HTTP/browser review tests.
func TestExportReviewBrowserFixture(t *testing.T) {
	directory := os.Getenv("REVIEW_E2E_DIRECTORY")
	if directory == "" {
		t.Skip("optional browser fixture export")
	}
	riichi, samples := auditBenchmarkSamples(t, "participants")
	leping, local := lepingBenchmarkSamples(t, "participants")
	store, err := sqlite.Open(ctx, filepath.Join(directory, "review.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	storeReviewSample(t, store, riichi, samples[len(samples)-1], leping)
	storeReviewSample(t, store, leping, local[len(local)-1], riichi)
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewSelfConcurrentActions(t *testing.T) {
	h, rid, sid := reviewSynthetic(t, "participants")
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			for range 8 {
				page, err := h.Review(ctx, "alice", sid, sid+"/hand/1", "self", 0, 1)
				if err != nil || len(page.Frames) != 1 || len(page.Frames[0].Views) != 1 || page.Frames[0].Views[0].Seat != "0" {
					t.Errorf("concurrent self replay: %v", err)
					return
				}
			}
		})
	}
	finishSynthetic(t, h, rid, sid)
	workers.Wait()
}
