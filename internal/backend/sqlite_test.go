package backend

import (
	"bytes"
	"path/filepath"
	"testing"

	"mahjong/internal/storage"
	api "mahjong/pkg/engineapi"

	"mahjong/internal/storage/sqlite"
	"mahjong/internal/testengine"
)

func TestSQLiteSessionRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backend.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	engine := &testengine.Engine{ID: "sqlite-test"}
	h, rid, sid := setup(t, engine, store)
	mustOK(t, action(h, "alice", rid, sid, "d0", "accepted-before-restart"))
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	restored, err := New(store, engine)
	if err != nil {
		t.Fatal(err)
	}
	if err = restored.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	mustOK(t, action(restored, "alice", rid, sid, "d0", "accepted-before-restart"))
	_, d, err := restored.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := d.Sessions[sid]
	if s.Accounts["0"].Balance != 90 || s.Revision != 2 {
		t.Fatal("restart duplicated ledger")
	}
	if _, err = restored.Replay(ctx, "alice", sid, 1); err != nil {
		t.Fatal(err)
	}
	mustOK(t, action(restored, "bob", rid, sid, "d1", "finish-after-restart"))
	_, d, err = restored.load(ctx)
	if err != nil || d.Sessions[sid].Status != "ended" {
		t.Fatal("restored session did not finish", err)
	}
}

func TestSQLiteRejectsUnsupportedSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unsupported.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.DB.ExecContext(ctx, "UPDATE schema_meta SET version=4 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = sqlite.Open(ctx, path); code(err) != "VERSION_UNSUPPORTED" {
		t.Fatal("unsupported SQLite was accepted", err)
	}
}

func TestSQLiteActualGamesAppendAndProjectionIntegrity(t *testing.T) {
	riichi, riichiSamples := auditBenchmarkSamples(t, "participants")
	leping, lepingSamples := lepingBenchmarkSamples(t, "participants")
	for _, game := range []struct {
		engine  api.Engine
		samples []*Session
	}{{riichi, riichiSamples}, {leping, lepingSamples}} {
		t.Run(game.engine.Describe().EngineID, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "actual.sqlite")
			store, err := sqlite.Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = store.Close() }()
			h, err := New(store, game.engine)
			if err != nil {
				t.Fatal(err)
			}
			first := game.samples[0]
			_, err = store.DB.ExecContext(ctx, `CREATE TRIGGER immutable_commits_update BEFORE UPDATE ON session_commits BEGIN SELECT RAISE(ABORT,'immutable evidence'); END`)
			if err != nil {
				t.Fatal(err)
			}
			var original []byte
			for i, sample := range game.samples {
				base, data, err := h.load(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					data.Rooms[first.RoomID] = &Room{ID: first.RoomID, Host: first.Members[0].User, Kind: "match", Status: "running", SessionID: first.ID, Binding: first.Binding, VerificationPolicy: "participants", Members: first.Members}
				}
				data.Sessions[sample.ID] = cloneSession(sample)
				if err = h.save(ctx, base, data); err != nil {
					t.Fatal("append", sample.Revision, err)
				}
				var raw []byte
				if err = store.DB.QueryRowContext(ctx, "SELECT commit_data FROM session_commits WHERE session_id=? AND step=1", first.ID).Scan(&raw); err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					original = raw
				} else if !bytes.Equal(original, raw) {
					t.Fatal("old evidence was rewritten")
				}
			}
			last := game.samples[len(game.samples)-1]
			state, err := store.Read(ctx, storage.Query{Scope: storage.SessionScope, SessionID: last.ID})
			if err != nil {
				t.Fatal(err)
			}
			row := state.Sessions[last.ID]
			batches := 0
			for _, commit := range last.History {
				batches += len(commit.Ledger)
			}
			if row.TotalSteps != last.Revision || len(row.Hands) < 2 || len(row.Segments) != len(row.Hands) || len(row.Ledger) != batches {
				t.Fatal("missing normalized history projections", row.TotalSteps, len(row.Hands), len(row.Segments), len(row.Ledger), batches)
			}
			if err = storage.ValidateSessionProjection(row); err != nil {
				t.Fatal(err)
			}
			cold, err := New(store, game.engine)
			if err != nil {
				t.Fatal(err)
			}
			if err = cold.Recover(ctx); err != nil {
				t.Fatal("recover", err)
			}
			if _, err = cold.Audit(ctx, last.Members[0].User, last.ID, nil); err != nil {
				t.Fatal("audit", err)
			}
			if _, err = store.DB.ExecContext(ctx, "UPDATE session_accounts SET initial_balance=initial_balance+1 WHERE session_id=? AND account_id=?", last.ID, string(last.Members[0].Seat)); err != nil {
				t.Fatal(err)
			}
			if _, err = cold.Audit(ctx, last.Members[0].User, last.ID, nil); code(err) != "CORRUPT_STATE" {
				t.Fatal("forged initial balance accepted", err)
			}
			if _, err = store.DB.ExecContext(ctx, "UPDATE session_accounts SET initial_balance=initial_balance-1 WHERE session_id=? AND account_id=?", last.ID, string(last.Members[0].Seat)); err != nil {
				t.Fatal(err)
			}
			if _, err = store.DB.ExecContext(ctx, "DROP TRIGGER immutable_commits_update"); err != nil {
				t.Fatal(err)
			}
			if _, err = store.DB.ExecContext(ctx, "UPDATE session_commits SET commit_data=? WHERE session_id=? AND step=1", []byte(`{}`), last.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = cold.Audit(ctx, last.Members[0].User, last.ID, nil); code(err) != "CORRUPT_STATE" {
				t.Fatal("rewritten old evidence accepted", err)
			}
		})
	}
}
