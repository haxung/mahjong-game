package memory

import (
	"context"
	"sync"

	"mahjong/internal/storage"
)

type Store struct {
	mu    sync.Mutex
	state *storage.State
}

var _ storage.Store = (*Store)(nil)

func (s *Store) Read(ctx context.Context, q storage.Query) (*storage.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.state == nil {
		s.state = storage.NewState()
	}
	return selectState(s.state, q)
}
func (s *Store) Commit(ctx context.Context, tx storage.Transaction) error {
	owned, err := storage.OwnTransaction(tx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return err
	}
	if s.state == nil {
		s.state = storage.NewState()
	}
	next, err := apply(s.state, owned)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	s.state = next
	return nil
}
