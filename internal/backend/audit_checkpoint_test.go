package backend

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"mahjong/internal/storage/sqlite"
	"mahjong/internal/testengine"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	api "mahjong/pkg/engineapi"
)

type checkpointCountingEngine struct {
	api.Engine
	calls int
}

func (e *checkpointCountingEngine) Start(r api.StartRequest) (api.Transition, error) {
	e.calls++
	return e.Engine.Start(r)
}
func (e *checkpointCountingEngine) Handle(s api.State, i api.Input) (api.Transition, error) {
	e.calls++
	return e.Engine.Handle(s, i)
}

func checkpointHost(t *testing.T, store storage.Store, engine api.Engine, key []byte) *Host {
	t.Helper()
	registry, err := NewRegistry([]api.Engine{engine})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewWithRegistry(ctx, store, registry, WithAuditCheckpointKey(key))
	if err != nil {
		t.Fatal(err)
	}
	h.now = func() time.Time { return time.Unix(1000, 0) }
	return h
}
func TestCheckpointRecovery(t *testing.T) {
	_, store, engine, rid, sid := setupAuditRiichi(t)
	key := bytes.Repeat([]byte{42}, 32)
	counted := &checkpointCountingEngine{Engine: engine}
	signed := checkpointHost(t, store, counted, key)
	// Unsigned sessions require full replay before a trusted checkpoint can be saved.
	if err := signed.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if counted.calls == 0 {
		t.Fatal("missing checkpoint skipped replay")
	}
	_, data, err := signed.load(ctx)
	if err != nil || data.Sessions[sid].Checkpoint == nil {
		t.Fatal("checkpoint not persisted", err)
	}
	coldEngine := &checkpointCountingEngine{Engine: engine}
	cold := checkpointHost(t, store, coldEngine, key)
	if err := cold.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if coldEngine.calls != 0 {
		t.Fatal("signed recovery executed rules", coldEngine.calls)
	}
	discardThroughHost(t, cold, rid, sid)
	after := checkpointHost(t, store, &checkpointCountingEngine{Engine: engine}, key)
	if err := after.Recover(ctx); err != nil {
		t.Fatal("updated checkpoint", err)
	}
	// A host without a key still verifies semantically by full replay.
	plainEngine := &checkpointCountingEngine{Engine: engine}
	if err := checkpointHost(t, store, plainEngine, nil).Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if plainEngine.calls == 0 {
		t.Fatal("disabled signing skipped replay")
	}
}
func TestCheckpointTampering(t *testing.T) {
	for _, kind := range []string{"state", "history", "history-rehashed", "account", "material", "mac", "revision", "wrong-key"} {
		t.Run(kind, func(t *testing.T) {
			_, store, engine, _, sid := setupAuditRiichi(t)
			key := bytes.Repeat([]byte{42}, 32)
			signed := checkpointHost(t, store, engine, key)
			if err := signed.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			_, data, err := signed.load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			s := data.Sessions[sid]
			switch kind {
			case "state":
				s.Blob.Data = append(s.Blob.Data, ' ')
			case "history", "history-rehashed":
				s.History[0].Timers = nil
				s.History[0].Digest = "tampered"
			case "account":
				for k, a := range s.Accounts {
					a.Balance++
					s.Accounts[k] = a
					break
				}
			case "material":
				s.Deals[0].Seed[0] ^= 1
			case "mac":
				s.Checkpoint.MAC = "00"
			case "revision":
				s.Revision++
			case "wrong-key":
				key = bytes.Repeat([]byte{43}, 32)
			}
			if kind == "history-rehashed" {
				entry, err := newAuditEntry(s, nil)
				if err != nil {
					t.Fatal(err)
				}
				s.Checkpoint.RecordDigest = entry.report.RecordDigest
			}
			cold := checkpointHost(t, store, engine, key)
			if _, err := cold.auditSession(s); code(err) != "CORRUPT_STATE" {
				t.Fatal("accepted tampering", err)
			}
		})
	}
}
func TestCheckpointKeyOwnership(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	option := WithAuditCheckpointKey(key)
	key[0] = 2
	h := &Host{}
	if err := option(h); err != nil {
		t.Fatal(err)
	}
	if h.checkpointKey[0] != 1 {
		t.Fatal("shared key bytes")
	}
	if err := WithAuditCheckpointKey([]byte("short"))(&Host{}); code(err) != "INVALID_CHECKPOINT_KEY" {
		t.Fatal(err)
	}
}
func TestCheckpointPersistsOnlyVerifiedState(t *testing.T) {
	_, store, engine, _, sid := setupAuditRiichi(t)
	h := checkpointHost(t, store, engine, bytes.Repeat([]byte{1}, 32))
	if err := h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	base, data, err := h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data.Sessions[sid].Blob.Digest = "forged"
	data.Sessions[sid].Status = "paused"
	if err := h.save(ctx, base, data); err != nil {
		t.Fatal(err)
	}
	_, data, err = h.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if data.Sessions[sid].Checkpoint != nil {
		t.Fatal("signed corrupt snapshot")
	}
	encoded, err := json.Marshal(data.Sessions[sid])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte("audit_checkpoint")) {
		t.Fatal("invalid checkpoint retained")
	}
}

func TestCheckpointCommitFailureAndLostAck(t *testing.T) {
	store := &failingStore{}
	engine := &testengine.Engine{ID: "checkpoint-failure"}
	h, rid, sid := setup(t, engine, store)
	if err := WithAuditCheckpointKey(bytes.Repeat([]byte{7}, 32))(h); err != nil {
		t.Fatal(err)
	}
	if err := h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	store.fail = true
	if r := action(h, "alice", rid, sid, "d0", "retry"); r.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(r)
	}
	entry, _ := h.audits.Load(sid)
	if entry.(auditEntry).report.Revision != 1 {
		t.Fatal("failed write promoted candidate")
	}
	store.fail = false
	store.uncertain = true
	if r := action(h, "alice", rid, sid, "d0", "retry"); r.Code != "SERVICE_UNAVAILABLE" {
		t.Fatal(r)
	}
	store.uncertain = false
	mustOK(t, action(h, "alice", rid, sid, "d0", "retry"))
	registry, err := NewRegistry([]api.Engine{engine})
	if err != nil {
		t.Fatal(err)
	}
	cold, err := NewWithRegistry(ctx, store, registry, WithAuditCheckpointKey(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	if err := cold.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	_, data, err := cold.load(ctx)
	if err != nil || data.Sessions[sid].Accounts["0"].Balance != 90 {
		t.Fatal("retry duplicated ledger", err)
	}
}

func TestCheckpointSQLiteRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checkpoint.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	engine := &testengine.Engine{ID: "checkpoint-sqlite"}
	h, rid, sid := setup(t, engine, store)
	key := bytes.Repeat([]byte{9}, 32)
	if err := WithAuditCheckpointKey(key)(h); err != nil {
		t.Fatal(err)
	}
	if err := h.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	mustOK(t, action(h, "alice", rid, sid, "d0", "before-restart"))
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	counted := &checkpointCountingEngine{Engine: engine}
	registry, err := NewRegistry([]api.Engine{counted})
	if err != nil {
		t.Fatal(err)
	}
	cold, err := NewWithRegistry(ctx, store, registry, WithAuditCheckpointKey(key))
	if err != nil {
		t.Fatal(err)
	}
	if err := cold.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if counted.calls != 0 {
		t.Fatal("SQLite checkpoint replayed rules")
	}
	mustOK(t, action(cold, "bob", rid, sid, "d1", "after-restart"))
}

func TestCheckpointNewGame(t *testing.T) {
	store := &memory.Store{}
	engine := &testengine.Engine{ID: "checkpoint-new"}
	key := bytes.Repeat([]byte{3}, 32)
	h := checkpointHost(t, store, engine, key)
	out := h.Do(ctx, "alice", Request{Protocol: "v1.0.0", ID: id(), Type: "room.create", Engine: engine.ID})
	mustOK(t, out)
	var room Room
	if err := json.Unmarshal(out.Data, &room); err != nil {
		t.Fatal(err)
	}
	mustOK(t, command(h, "bob", "room.join", room.ID))
	mustOK(t, command(h, "alice", "room.ready", room.ID))
	mustOK(t, command(h, "bob", "room.ready", room.ID))
	mustOK(t, command(h, "alice", "room.start", room.ID))
	counted := &checkpointCountingEngine{Engine: engine}
	cold := checkpointHost(t, store, counted, key)
	if err := cold.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if counted.calls != 0 {
		t.Fatal("new game checkpoint missing")
	}
	mustOK(t, command(cold, "alice", "room.dissolve", room.ID))
	_, data, err := cold.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sid := data.Rooms[room.ID].SessionID
	if data.Sessions[sid].Checkpoint == nil {
		t.Fatal("cancelled session lost checkpoint")
	}
	if _, err := checkpointHost(t, store, engine, key).auditSession(data.Sessions[sid]); err != nil {
		t.Fatal(err)
	}
}
