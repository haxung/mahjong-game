package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"mahjong/internal/storage"
)

func TestDurabilityConfiguration(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	var mode string
	var sync, busy, foreignKeys int
	if err = s.DB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err = s.DB.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&sync); err != nil {
		t.Fatal(err)
	}
	if err = s.DB.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatal(err)
	}
	if err = s.DB.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" || sync != 2 || busy != 5000 || foreignKeys != 1 {
		t.Fatalf("pragmas: %s %d %d %d", mode, sync, busy, foreignKeys)
	}
}
func TestInvalidPath(t *testing.T) {
	for _, path := range []string{"", ":memory:"} {
		if _, err := Open(context.Background(), path); err == nil {
			t.Fatal("accepted invalid path", path)
		}
	}
}

func TestRefusesOldOrIncompleteSchemasWithoutRewriting(t *testing.T) {
	for _, version := range []string{"5", "v0.1.0", "v2.0.0"} {
		t.Run(version, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "version.sqlite")
			s, err := Open(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.DB.Exec("UPDATE schema_meta SET version=?", version); err != nil {
				t.Fatal(err)
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err = Open(context.Background(), path); !errors.Is(err, storage.ErrVersion) {
				t.Fatal("accepted schema", version, err)
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			var retained string
			if err = db.QueryRow("SELECT version FROM schema_meta").Scan(&retained); err != nil || retained != version {
				t.Fatal("rejected schema changed", retained, err)
			}
		})
	}
	t.Run("wrong_table_set", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "incomplete.sqlite")
		s, err := Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.DB.Exec("ALTER TABLE session_audit_segments RENAME TO wrong_name"); err != nil {
			t.Fatal(err)
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err = Open(context.Background(), path); !errors.Is(err, storage.ErrCorrupt) {
			t.Fatal("accepted incomplete schema", err)
		}
	})
	t.Run("unmarked_database", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "unmarked.sqlite")
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("CREATE TABLE unrelated(id TEXT PRIMARY KEY)"); err != nil {
			t.Fatal(err)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err = Open(context.Background(), path); !errors.Is(err, storage.ErrVersion) {
			t.Fatal("accepted unmarked database", err)
		}
	})
}
