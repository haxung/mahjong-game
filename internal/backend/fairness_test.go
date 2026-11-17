package backend

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/sqlite"
	"mahjong/internal/testengine"
	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

func finishSynthetic(t *testing.T, h *Host, rid, sid string) {
	t.Helper()
	mustOK(t, action(h, "alice", rid, sid, "d0", id()))
	mustOK(t, action(h, "bob", rid, sid, "d1", id()))
}
func TestVerificationPrivacyAndTampering(t *testing.T) {
	h, rid, sid := setup(t, &testengine.Engine{ID: "proof"}, &memory.Store{})
	if _, err := h.Verification(ctx, "alice", sid); code(err) != "VERIFICATION_NOT_AVAILABLE" {
		t.Fatal("early release", err)
	}
	snapshot, err := h.Snapshot(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	retained := snapshot.Views[0].Commitments[0]
	_, d, _ := h.load(ctx)
	secret := d.Sessions[sid].Deals[0]
	records, err := h.Records(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{snapshot, records} {
		b, _ := json.Marshal(v)
		for _, value := range [][]byte{secret.Seed, secret.Salt} {
			if bytes.Contains(b, []byte(base64.StdEncoding.EncodeToString(value))) {
				t.Fatal("seed or salt leaked")
			}
		}
	}
	finishSynthetic(t, h, rid, sid)
	report, err := h.Verification(ctx, "alice", sid)
	if err != nil || len(report.Materials) != 1 {
		t.Fatal(err)
	}
	if err = fairness.Verify(retained, report.Materials[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = h.Verification(ctx, "eve", sid); code(err) != "FORBIDDEN" {
		t.Fatal("outsider saw participants proof", err)
	}
	if _, err = h.Verification(ctx, "", sid); code(err) != "UNAUTHENTICATED" {
		t.Fatal("anonymous access", err)
	}
	_, d, _ = h.load(ctx)
	d.Sessions[sid].Deals[0].Seed[0] ^= 1
	injectSession(h, d.Sessions[sid])
	if _, err = h.Verification(ctx, "alice", sid); code(err) != "CORRUPT_STATE" {
		t.Fatal("corrupt proof exposed", err)
	}
}
func TestVerificationPoliciesAndAbnormalEnd(t *testing.T) {
	for _, policy := range []string{"public", "never", "participants"} {
		t.Run(policy, func(t *testing.T) {
			h, _ := New(&memory.Store{}, &testengine.Engine{ID: "proof"})
			out := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "proof", VerificationPolicy: policy})
			mustOK(t, out)
			var r Room
			if err := json.Unmarshal(out.Data, &r); err != nil {
				t.Fatal(err)
			}
			mustOK(t, command(h, "bob", "room.join", r.ID))
			mustOK(t, command(h, "alice", "room.ready", r.ID))
			mustOK(t, command(h, "bob", "room.ready", r.ID))
			mustOK(t, command(h, "alice", "room.start", r.ID))
			_, d, _ := h.load(ctx)
			sid := d.Rooms[r.ID].SessionID
			if policy == "participants" {
				mustOK(t, command(h, "alice", "room.dissolve", r.ID))
				mustOK(t, command(h, "bob", "room.dissolve", r.ID))
				if _, err := h.Verification(ctx, "alice", sid); code(err) != "VERIFICATION_NOT_AVAILABLE" {
					t.Fatal("cancelled session exposed", err)
				}
				return
			}
			finishSynthetic(t, h, r.ID, sid)
			for _, user := range []string{"alice", "eve"} {
				_, err := h.Verification(ctx, user, sid)
				if policy == "public" && err != nil {
					t.Fatal(err)
				}
				if policy == "never" && code(err) != "FORBIDDEN" {
					t.Fatal("never policy exposed", err)
				}
			}
		})
	}
}

type prepareStore struct {
	memory.Store
	failDeal       bool
	failApply      bool
	failAtRevision uint64
}

func (s *prepareStore) Commit(ctx context.Context, changes storage.Transaction) error {
	for _, change := range changes.Sessions {
		session := change.Head
		if s.failDeal && session.PendingDeal != "" {
			return errors.New("prepare failed")
		}
		if s.failApply && session.Revision > 0 || s.failAtRevision > 0 && session.Revision == s.failAtRevision && session.PendingDeal == "" {
			return errors.New("apply failed")
		}
	}
	return s.Store.Commit(ctx, changes)
}

type checkedEngine struct {
	api.Engine
	store storage.Store
	calls int
	seeds [][]byte
	t     *testing.T
}

func (e *checkedEngine) Start(r api.StartRequest) (api.Transition, error) {
	_, d, err := (&Host{store: e.store}).load(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	s := d.Sessions[r.SessionID]
	if s == nil || len(s.Deals) == 0 || !bytes.Equal(s.Deals[0].Seed, r.RandomMaterial) {
		e.t.Fatal("engine dealt before commitment persisted")
	}
	// Auditing may rerun the same pure Start after its original hand committed.
	historical := s.Revision > 0 && fingerprint(s.Start) == fingerprint(r)
	if !historical {
		if s.PendingDeal != r.HandID || s.Revision != 0 || len(s.Deals) != 1 {
			e.t.Fatal("engine dealt before commitment persisted")
		}
		e.calls++
		e.seeds = append(e.seeds, bytes.Clone(r.RandomMaterial))
	}
	return e.Engine.Start(r)
}
func TestPreparedCommitmentSurvivesRetry(t *testing.T) {
	store := &prepareStore{failApply: true}
	engine := &checkedEngine{Engine: &testengine.Engine{ID: "proof"}, store: store, t: t}
	h, rid, sid := setup(t, engine, store)
	_, d, _ := h.load(ctx)
	original := d.Sessions[sid].Deals[0]
	if d.Sessions[sid].Status != "preparing" || engine.calls != 1 {
		t.Fatal("failed final commit published state")
	}
	store.failApply = false
	restored, err := New(store, engine)
	if err != nil {
		t.Fatal(err)
	}
	if err = restored.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err = restored.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, _ = restored.load(ctx)
	if engine.calls != 2 || !bytes.Equal(engine.seeds[0], engine.seeds[1]) || d.Sessions[sid].Deals[0].Commitment.Hash != original.Commitment.Hash {
		t.Fatal("retry changed seed or commitment")
	}
	finishSynthetic(t, restored, rid, sid)
	proof, err := restored.Verification(ctx, "alice", sid)
	if err != nil {
		t.Fatal(err)
	}
	if err = fairness.Verify(original.Commitment, proof.Materials[0]); err != nil {
		t.Fatal(err)
	}
}
func TestPrepareFailureNeverCallsEngine(t *testing.T) {
	store := &prepareStore{failDeal: true}
	engine := &checkedEngine{Engine: &testengine.Engine{ID: "proof"}, store: store, t: t}
	h, _ := New(store, engine)
	out := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: "proof"})
	mustOK(t, out)
	var r Room
	if err := json.Unmarshal(out.Data, &r); err != nil {
		t.Fatal(err)
	}
	mustOK(t, command(h, "bob", "room.join", r.ID))
	mustOK(t, command(h, "alice", "room.ready", r.ID))
	mustOK(t, command(h, "bob", "room.ready", r.ID))
	if response := command(h, "alice", "room.start", r.ID); response.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(response)
	}
	if engine.calls != 0 {
		t.Fatal("uncommitted seed consumed")
	}
}
func TestSQLiteProofSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fairness.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	engine := &testengine.Engine{ID: "proof"}
	h, rid, sid := setup(t, engine, store)
	snapshot, err := h.Snapshot(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	retained := snapshot.Views[0].Commitments[0]
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	h, err = New(store, engine)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = h.Verification(ctx, "alice", sid); code(err) != "VERIFICATION_NOT_AVAILABLE" {
		t.Fatal("restart exposed seed", err)
	}
	finishSynthetic(t, h, rid, sid)
	report, err := h.Verification(ctx, "alice", sid)
	if err != nil {
		t.Fatal(err)
	}
	if err = fairness.Verify(retained, report.Materials[0]); err != nil {
		t.Fatal(err)
	}
}
func TestMultipleHandsRemainSealed(t *testing.T) {
	h, rid, sid := setup(t, &testengine.Engine{ID: "proof", Entropy: true}, &memory.Store{})
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	_, d, _ := h.load(ctx)
	s := d.Sessions[sid]
	if len(s.Deals) != 2 || s.PendingDeal != "" || s.Deals[0].Commitment.Hash == s.Deals[1].Commitment.Hash {
		t.Fatal("missing independent hand commitment")
	}
	if _, err := h.Verification(ctx, "alice", sid); code(err) != "VERIFICATION_NOT_AVAILABLE" {
		t.Fatal("early hand seed exposed", err)
	}
	mustOK(t, action(h, "alice", rid, sid, "d1", id()))
	report, err := h.Verification(ctx, "alice", sid)
	if err != nil || len(report.Materials) != 2 {
		t.Fatal(err)
	}
	for _, m := range report.Materials {
		if err = fairness.Verify(m.Commitment, m); err != nil {
			t.Fatal(err)
		}
	}
}

type checkedEntropyEngine struct {
	*checkedEngine
	entropySeeds [][]byte
}

func (e *checkedEntropyEngine) Handle(state api.State, in api.Input) (api.Transition, error) {
	if in.Entropy != nil {
		_, d, err := (&Host{store: e.store}).load(ctx)
		if err != nil {
			e.t.Fatal(err)
		}
		found, live := false, false
		for _, s := range d.Sessions {
			if m := s.pendingMaterial(); m != nil && m.Commitment.Context.RequestID == in.Entropy.RequestID && bytes.Equal(m.Seed, in.Entropy.Material) {
				found = true
				live = true
			}
			for _, record := range s.History {
				if record.Input != nil && record.Input.Entropy != nil && record.Input.Entropy.RequestID == in.Entropy.RequestID && bytes.Equal(record.Input.Entropy.Material, in.Entropy.Material) {
					found = true
				}
			}
		}
		if !found {
			e.t.Fatal("entropy consumed before commitment persisted")
		}
		if live {
			e.entropySeeds = append(e.entropySeeds, bytes.Clone(in.Entropy.Material))
		}
	}
	return e.Engine.Handle(state, in)
}
func TestEntropyCommitmentSurvivesFailedApply(t *testing.T) {
	store := &prepareStore{}
	engine := &checkedEntropyEngine{checkedEngine: &checkedEngine{Engine: &testengine.Engine{ID: "proof", Entropy: true}, store: store, t: t}}
	h, rid, sid := setup(t, engine, store)
	store.failAtRevision = 2
	if err := h.Tick(ctx); err == nil {
		t.Fatal("injected apply failure not observed")
	}
	_, d, _ := h.load(ctx)
	pending := d.Sessions[sid].pendingMaterial()
	if pending == nil {
		t.Fatal("commitment was not staged")
	}
	retained := pending.Commitment
	store.failAtRevision = 0
	if err := h.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if len(engine.entropySeeds) != 2 || !bytes.Equal(engine.entropySeeds[0], engine.entropySeeds[1]) {
		t.Fatal("retry changed later hand seed")
	}
	mustOK(t, action(h, "alice", rid, sid, "d1", id()))
	report, err := h.Verification(ctx, "alice", sid)
	if err != nil {
		t.Fatal(err)
	}
	if err = fairness.Verify(retained, report.Materials[1]); err != nil {
		t.Fatal(err)
	}
}
