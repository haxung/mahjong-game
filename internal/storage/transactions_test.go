package storage_test

import (
	"context"
	"errors"
	"testing"

	"mahjong/internal/storage"
)

func TestReceiptAtomicityAndOwnership(t *testing.T) {
	stores(t, func(t *testing.T, s storage.Store) {
		ctx := context.Background()
		tx := roomTx("a", "u")
		key := storage.ReceiptKey{UserID: "u", RequestID: "one"}
		response := storage.Response{Code: "OK", Data: []byte(`{"value":1}`)}
		tx.Receipts = []storage.ReceiptChange{{Key: key, Value: storage.Receipt{Hash: "hash", Response: response}}}
		if err := s.Commit(ctx, tx); err != nil {
			t.Fatal(err)
		}
		response.Data[2] = 'z'
		row, err := s.Read(ctx, storage.Query{Scope: storage.ReceiptScope, UserID: "u", RequestID: "one"})
		if err != nil {
			t.Fatal(err)
		}
		if string(row.Receipts[key].Value.Response.Data) != `{"value":1}` {
			t.Fatal("response aliases caller")
		}
		next := roomTx("b", "v")
		next.Receipts = tx.Receipts
		if err = s.Commit(ctx, next); !errors.Is(err, storage.ErrConflict) {
			t.Fatal("duplicate receipt accepted", err)
		}
		rooms, err := s.Read(ctx, storage.Query{Scope: storage.RoomScope, RoomID: "b"})
		if err != nil || rooms.Rooms["b"].Value != nil {
			t.Fatal("duplicate receipt did not roll back room", err)
		}
	})
}
