package main

import (
	"context"
	"path/filepath"
	"testing"

	"mahjong/internal/storage"
)

func TestStorageSelection(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "local.sqlite")
	s, closeStore, err := openStore(ctx, "", path, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Commit(ctx, storage.Transaction{Receipts: []storage.ReceiptChange{{Key: storage.ReceiptKey{UserID: "u", RequestID: "saved"}, Value: storage.Receipt{Hash: "hash", Response: storage.Response{Code: "OK", Data: []byte(`{"saved":true}`)}}}}}); err != nil {
		t.Fatal(err)
	}
	if err = closeStore(); err != nil {
		t.Fatal(err)
	}
	s, closeStore, err = openStore(ctx, "sqlite", path, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeStore() }()
	state, err := s.Read(ctx, storage.Query{Scope: storage.ReceiptScope, UserID: "u", RequestID: "saved"})
	if err != nil || state.Receipts[storage.ReceiptKey{UserID: "u", RequestID: "saved"}].Value == nil {
		t.Fatal("default store not persistent", err)
	}
	if _, closeMemory, err := openStore(ctx, "memory", "", "", true); err != nil {
		t.Fatal(err)
	} else if err = closeMemory(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][3]string{{"unknown", "", ""}, {"postgres", "", ""}, {"sqlite", path, "postgres://unused"}, {"memory", path, ""}} {
		if _, _, err := openStore(ctx, args[0], args[1], args[2], true); err == nil {
			t.Fatal("invalid config accepted", args)
		}
	}
	if _, _, err := openStore(ctx, "memory", "", "", false); err == nil {
		t.Fatal("non-development memory store accepted")
	}
}
