package backend

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"time"

	"mahjong/internal/storage"

	"github.com/google/uuid"
)

const (
	RoomFriend = "friend"
	RoomMatch  = "match"
)

type RoomCodeConfig struct {
	IssueLength int
	ReuseDelay  time.Duration
}

func WithRoomCodes(config RoomCodeConfig) HostOption {
	return func(h *Host) error {
		if !validCodeLength(config.IssueLength) || config.ReuseDelay <= 0 || !storage.TimestampValid(h.now().UTC().Add(config.ReuseDelay)) {
			return fail("INVALID_ROOM_CODE_CONFIG")
		}
		h.roomCodes = config
		return nil
	}
}

type RoomCode = storage.RoomCode
type RoomCodePool = storage.RoomCodePool

func uuid7() string              { return uuid.Must(uuid.NewV7()).String() }
func validCodeLength(n int) bool { return n >= 5 && n <= 8 }
func validJoinCode(code string) bool {
	if !validCodeLength(len(code)) {
		return false
	}
	for _, b := range code {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}
func codeSpace(length int) uint64 {
	var size uint64 = 1
	for range length {
		size *= 10
	}
	return size
}
func randomBelow(size uint64) (uint64, error) {
	value, err := rand.Int(rand.Reader, new(big.Int).SetUint64(size))
	if err != nil {
		return 0, err
	}
	return value.Uint64(), nil
}
func (h *Host) allocateCode(d *Data, r *Room, now time.Time) error {
	length := h.roomCodes.IssueLength
	key := strconv.Itoa(length)
	size := codeSpace(length)
	pool := d.CodePools[key]
	if pool == nil {
		offset, err := randomBelow(size)
		if err != nil {
			return err
		}
		step, err := randomBelow(size)
		if err != nil {
			return err
		}
		for step%2 == 0 || step%5 == 0 {
			step, err = randomBelow(size)
			if err != nil {
				return err
			}
		}
		pool = &RoomCodePool{Offset: offset, Step: step}
		d.CodePools[key] = pool
	}
	code := ""
	if pool.Next < size {
		code = fmt.Sprintf("%0*d", length, (pool.Offset+pool.Step*pool.Next)%size)
		if d.RoomCodes[code] != nil {
			return fail("CORRUPT_STATE")
		}
		pool.Next++
	} else {
		candidates := make([]string, 0)
		for candidate, record := range d.RoomCodes {
			if len(candidate) == length && record.RoomID == "" && !now.Before(record.ReusableAt) {
				candidates = append(candidates, candidate)
			}
		}
		if len(candidates) == 0 {
			return fail("ROOM_CODE_UNAVAILABLE")
		}
		sort.Strings(candidates)
		index, err := randomBelow(uint64(len(candidates)))
		if err != nil {
			return err
		}
		code = candidates[index]
	}
	d.RoomCodes[code] = &RoomCode{RoomID: r.ID}
	r.JoinCode = code
	return nil
}
func (h *Host) releaseRoomCodes(d *Data, now time.Time) {
	for _, record := range d.RoomCodes {
		if record.RoomID == "" {
			continue
		}
		if room := d.Rooms[record.RoomID]; room != nil && room.Status != "closed" {
			continue
		}
		if room := d.Rooms[record.RoomID]; room != nil {
			room.JoinCode = ""
		}
		record.RoomID = ""
		record.ReleasedAt = now
		record.ReusableAt = now.Add(h.roomCodes.ReuseDelay)

	}
}
func validateRoomCodeRefs(d *Data, complete bool) error {
	for length, pool := range d.CodePools {
		n, err := strconv.Atoi(length)
		if err != nil || !validCodeLength(n) || strconv.Itoa(n) != length || pool == nil {
			return fail("CORRUPT_STATE")
		}
		size := codeSpace(n)
		if pool.Next > size || pool.Offset >= size || pool.Step >= size || pool.Step%2 == 0 || pool.Step%5 == 0 {
			return fail("CORRUPT_STATE")
		}
	}
	counts := map[string]uint64{}
	for code, record := range d.RoomCodes {
		if !validJoinCode(code) || record == nil || d.CodePools[strconv.Itoa(len(code))] == nil {
			return fail("CORRUPT_STATE")
		}
		counts[strconv.Itoa(len(code))]++
		if record.RoomID != "" {
			r := d.Rooms[record.RoomID]
			if r == nil || r.Kind != RoomFriend || r.Status == "closed" || r.JoinCode != code || !record.ReleasedAt.IsZero() || !record.ReusableAt.IsZero() {
				return fail("CORRUPT_STATE")
			}
		} else if record.ReleasedAt.IsZero() || !record.ReusableAt.After(record.ReleasedAt) {
			return fail("CORRUPT_STATE")
		}
	}
	for length, pool := range d.CodePools {
		if complete && counts[length] != pool.Next {
			return fail("CORRUPT_STATE")
		}
	}
	for key, r := range d.Rooms {
		if r.ID != key || (r.Kind != RoomFriend && r.Kind != RoomMatch) {
			return fail("CORRUPT_STATE")
		}
		if r.Kind == RoomMatch || r.Status == "closed" {
			if r.JoinCode != "" {
				return fail("CORRUPT_STATE")
			}
			continue
		}
		record := d.RoomCodes[r.JoinCode]
		if record == nil || record.RoomID != r.ID {
			return fail("CORRUPT_STATE")
		}
	}
	return nil
}

type RoomPreview struct {
	RoomID   string `json:"room_id"`
	JoinCode string `json:"join_code"`
	Host     string `json:"host"`
	Count    int    `json:"count"`
	Capacity int    `json:"capacity"`
	Status   string `json:"status"`
	Joinable bool   `json:"joinable"`
}

func (h *Host) ResolveRoom(ctx context.Context, user, joinCode string) (RoomPreview, error) {
	var out RoomPreview
	if user == "" || IsBotUser(user) {
		return out, fail("UNAUTHENTICATED")
	}
	if !validJoinCode(joinCode) {
		return out, fail("INVALID_PARAMETERS")
	}
	_, d, err := h.readContext(ctx, storage.Query{Scope: storage.CodeScope, JoinCode: joinCode})
	if err != nil {
		return out, err
	}
	record := d.RoomCodes[joinCode]
	if record == nil || record.RoomID == "" {
		return out, fail("ROOM_NOT_FOUND")
	}
	release, err := h.locks.acquire(ctx, "room:"+record.RoomID)
	if err != nil {
		return out, err
	}
	defer release()
	_, d, err = h.readContext(ctx, storage.Query{Scope: storage.CodeScope, JoinCode: joinCode})
	if err != nil {
		return out, err
	}
	current := d.RoomCodes[joinCode]
	if current == nil || current.RoomID != record.RoomID {
		return out, fail("ROOM_NOT_FOUND")
	}
	r := d.Rooms[current.RoomID]
	if r == nil || r.Kind != RoomFriend || r.Status == "closed" {
		return out, fail("ROOM_NOT_FOUND")
	}
	return RoomPreview{RoomID: r.ID, JoinCode: joinCode, Host: r.Host, Count: len(r.Members), Capacity: r.Binding.Rules.SeatCount, Status: r.Status, Joinable: r.Status == "waiting" && len(r.Members) < r.Binding.Rules.SeatCount}, nil
}

// RoomCodeUsage reports pool capacity without exposing room identities or codes.
type RoomCodeUsage struct {
	Conflicts int64
	Length    int
	Fresh     int64
	Active    int64
	Cooling   int64
	Reusable  int64
}

func (h *Host) RoomCodeUsage(ctx context.Context) ([]RoomCodeUsage, error) {
	state, err := h.store.Read(ctx, storage.Query{Scope: storage.UsageScope, At: h.now().UTC()})
	if err != nil {
		return nil, err
	}
	out := make([]RoomCodeUsage, 0, len(state.Usage))
	for _, value := range state.Usage {
		out = append(out, RoomCodeUsage{Length: value.Length, Fresh: value.Fresh, Active: value.Active, Cooling: value.Cooling, Reusable: value.Reusable, Conflicts: h.codeRetries[value.Length-5].Load()})
	}
	return out, nil
}
