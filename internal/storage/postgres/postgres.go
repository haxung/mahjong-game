package postgres

import (
	"context"
	"database/sql"

	_ "github.com/lib/pq"

	"mahjong/internal/storage/sqlstore"
)

type Store struct{ *sqlstore.Store }

func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	store := &Store{Store: &sqlstore.Store{DB: db, Postgres: true}}
	if err = store.Initialize(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}
