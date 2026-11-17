package main

import (
	"context"
	"errors"
	"fmt"

	"mahjong/internal/storage"
	"mahjong/internal/storage/memory"
	"mahjong/internal/storage/postgres"
	"mahjong/internal/storage/sqlite"
)

func openStore(ctx context.Context, driver, path, dsn string, dev bool) (storage.Store, func() error, error) {
	if driver == "" {
		driver = "sqlite"
		if dsn != "" {
			driver = "postgres"
		}
	}
	switch driver {
	case "sqlite":
		if dsn != "" {
			return nil, nil, errors.New("DATABASE_URL requires postgres storage")
		}
		if path == "" {
			path = "data/mahjong.sqlite"
		}
		s, err := sqlite.Open(ctx, path)
		if err != nil {
			return nil, nil, fmt.Errorf("open sqlite storage: %w", err)
		}
		return s, s.Close, nil
	case "postgres":
		if dsn == "" || path != "" {
			return nil, nil, errors.New("postgres requires DATABASE_URL and no SQLITE_PATH")
		}
		s, err := postgres.Open(ctx, dsn)
		if err != nil {
			return nil, nil, err
		}
		return s, s.Close, nil
	case "memory":
		if !dev || dsn != "" || path != "" {
			return nil, nil, errors.New("memory storage requires DEV_LOGIN=1 and no database path or URL")
		}
		return &memory.Store{}, func() error { return nil }, nil
	default:
		return nil, nil, errors.New("unsupported STORAGE_DRIVER")
	}
}
