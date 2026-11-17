package backend

import (
	"context"
	"sort"
	"sync"

	"mahjong/internal/storage"
)

type lockEntry struct {
	token chan struct{}
	refs  int
}
type keyLocks struct {
	mu      sync.Mutex
	entries map[string]*lockEntry
}

func (l *keyLocks) acquire(ctx context.Context, keys ...string) (func(), error) {
	return l.lock(ctx, false, keys)
}
func (l *keyLocks) try(keys ...string) (func(), bool) {
	release, err := l.lock(context.Background(), true, keys)
	return release, err == nil
}
func (l *keyLocks) lock(ctx context.Context, try bool, keys []string) (func(), error) {
	keys = append([]string(nil), keys...)
	sort.Strings(keys)
	unique := keys[:0]
	for _, k := range keys {
		if len(unique) == 0 || unique[len(unique)-1] != k {
			unique = append(unique, k)
		}
	}
	keys = unique
	l.mu.Lock()
	if l.entries == nil {
		l.entries = map[string]*lockEntry{}
	}
	entries := make([]*lockEntry, len(keys))
	for i, k := range keys {
		e := l.entries[k]
		if e == nil {
			e = &lockEntry{token: make(chan struct{}, 1)}
			e.token <- struct{}{}
			l.entries[k] = e
		}
		e.refs++
		entries[i] = e
	}
	l.mu.Unlock()
	held := 0
	release := func() {
		for i := held - 1; i >= 0; i-- {
			entries[i].token <- struct{}{}
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		for i, k := range keys {
			entries[i].refs--
			if entries[i].refs == 0 {
				delete(l.entries, k)
			}
		}
	}
	for _, e := range entries {
		if try {
			select {
			case <-e.token:
				held++
			default:
				release()
				return nil, context.DeadlineExceeded
			}
		} else {
			select {
			case <-ctx.Done():
				release()
				return nil, ctx.Err()
			case <-e.token:
				held++
			}
		}
	}
	return release, nil
}
func (h *Host) commandLocks(ctx context.Context, user string, q Request) (func(), error) {
	var keys []string
	if q.RoomID != "" {
		keys = append(keys, "room:"+q.RoomID)
	}
	if q.Type == "match.join" {
		binding, err := h.binding(q.Engine, q.Config)
		if err != nil {
			return nil, err
		}
		keys = append(keys, "pool:"+fingerprint(binding))
	}
	if q.Type == "match.cancel" || q.Type == "match.confirm" {
		_, d, err := h.readContext(ctx, storage.Query{Scope: storage.UserScope, UserID: user})
		if err != nil {
			return nil, err
		}
		if t := d.Tickets[user]; t != nil {
			keys = append(keys, "pool:"+fingerprint(t.Binding))
		}
	}
	return h.locks.acquire(ctx, keys...)
}
