// Package sqlstore implements the shared relational contract for SQLite and PostgreSQL.
package sqlstore

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"mahjong/internal/storage"
)

//go:embed schema.sqlite.sql
var sqliteSchema string

//go:embed schema.postgres.sql
var postgresSchema string

type Store struct {
	DB       *sql.DB
	Postgres bool
}

func (s *Store) Close() error { return s.DB.Close() }
func (s *Store) bind(query string) string {
	if !s.Postgres {
		return query
	}
	n := 0
	return replaceQuestions(query, func() string { n++; return "$" + strconv.Itoa(n) })
}
func replaceQuestions(s string, next func() string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '?' {
			b.WriteString(next())
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
func normalize(err error) error {
	if err == nil {
		return nil
	}
	var state interface{ SQLState() string }
	if errors.As(err, &state) {
		switch state.SQLState() {
		case "23505", "40001", "40P01":
			return storage.ErrConflict
		case "23503":
			return storage.ErrCorrupt
		case "23514", "23502":
			return storage.ErrInvalidMutation
		}
	}
	var code interface{ Code() int }
	if errors.As(err, &code) {
		switch code.Code() {
		case 1555, 2067:
			return storage.ErrConflict
		case 787:
			return storage.ErrCorrupt
		case 275, 1299:
			return storage.ErrInvalidMutation
		}
		if code.Code()&255 == 5 || code.Code()&255 == 6 {
			return storage.ErrConflict
		}
	}
	return err
}
func (s *Store) Initialize(ctx context.Context) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	query := "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'"
	if s.Postgres {
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema=current_schema() AND table_type='BASE TABLE'"
	}
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			_ = rows.Close()
			return err
		}
		tables[name] = true
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	if len(tables) > 0 {
		if !tables["schema_meta"] {
			return storage.ErrVersion
		}
		var version string
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT version FROM schema_meta WHERE id=1").Scan(&version); err != nil {
			return storage.ErrCorrupt
		}
		if version != storage.SchemaVersion {
			return storage.ErrVersion
		}
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_meta").Scan(&count); err != nil {
			return err
		}
		expected := []string{"schema_meta", "rooms", "room_members", "user_claims", "room_codes", "room_code_pools", "match_pools", "match_reservations", "match_tickets", "sessions", "session_members", "session_states", "session_commits", "session_service_events", "deal_materials", "session_accounts", "ledger_batches", "ledger_transfers", "command_receipts", "session_hands", "session_audit_segments"}
		if count != 1 || len(tables) != len(expected) {
			return storage.ErrCorrupt
		}
		for _, name := range expected {
			if !tables[name] {
				return storage.ErrCorrupt
			}
		}
		return tx.Commit()
	}
	ddl := sqliteSchema
	if s.Postgres {
		ddl = postgresSchema
	}
	for _, statement := range strings.Split(ddl, ";") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err = tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("create storage schema: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, s.bind("INSERT INTO schema_meta(id,version) VALUES(1,?)"), storage.SchemaVersion); err != nil {
		return err
	}
	return tx.Commit()
}
