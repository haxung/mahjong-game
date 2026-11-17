// Package storage defines scoped, transactional persistence independently of database drivers.
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

const SchemaVersion = "v1.0.0"

var (
	ErrInvalidMutation  = errors.New("INVALID_MUTATION")
	ErrConflict         = errors.New("STORE_CONFLICT")
	ErrRevisionOverflow = errors.New("STORE_REVISION_OVERFLOW")
	ErrVersion          = &api.Error{Code: "VERSION_UNSUPPORTED"}
	ErrCorrupt          = &api.Error{Code: "CORRUPT_STATE"}
)

type Scope string

const (
	CommandScope  Scope = "command"
	UserScope     Scope = "user"
	RoomScope     Scope = "room"
	PoolScope     Scope = "pool"
	SessionScope  Scope = "session"
	RecordsScope  Scope = "records"
	ScheduleScope Scope = "schedule"
	RecoveryScope Scope = "recovery"
	CodeScope     Scope = "code"
	UsageScope    Scope = "usage"
	ReceiptScope  Scope = "receipt"
)

// Query selects a bounded use-case context. Recovery is paged by stable session ID.
// HistoryFrom is a zero-based committed prefix already owned by the caller.
type Query struct {
	Scope                                                                           Scope
	UserID, RoomID, SessionID, PoolID, RequestID, JoinCode, After, HistorySessionID string
	PoolBinding                                                                     *api.Binding
	CodeLength                                                                      int
	At                                                                              time.Time
	Limit                                                                           int
	HistoryFrom                                                                     uint64
	HeadOnly, IncludeIdle                                                           bool
}

type Row[T any] struct {
	Revision uint64
	Value    *T
}
type SessionRow struct {
	Revision                              uint64
	WakeAt                                time.Time
	Value                                 *Session
	HistoryFrom                           uint64
	TotalSteps, TotalServices, TotalDeals uint64
	Hands                                 []Hand
	Segments                              []AuditSegment
	Ledger                                []LedgerRecord
	InitialAccounts                       map[string]api.Account
}
type Claim struct{ RoomID, TicketID string }
type MatchPool struct{ Binding api.Binding }
type ReceiptKey struct{ UserID, RequestID string }
type CodeUsage struct {
	Length                           int
	Fresh, Active, Cooling, Reusable int64
}

// State contains only records selected by Query; nil row values retain CAS versions.
type State struct {
	Rooms        map[string]Row[Room]
	Sessions     map[string]SessionRow
	Tickets      map[string]Row[Ticket]
	Reservations map[string]Row[Reservation]
	Receipts     map[ReceiptKey]Row[Receipt]
	Claims       map[string]Row[Claim]
	Codes        map[string]Row[RoomCode]
	CodePools    map[string]Row[RoomCodePool]
	Pools        map[string]Row[MatchPool]
	Usage        []CodeUsage
	Next         string
	Complete     bool
}

func NewState() *State {
	return &State{
		Rooms: map[string]Row[Room]{}, Sessions: map[string]SessionRow{}, Tickets: map[string]Row[Ticket]{},
		Reservations: map[string]Row[Reservation]{}, Receipts: map[ReceiptKey]Row[Receipt]{}, Claims: map[string]Row[Claim]{},
		Codes: map[string]Row[RoomCode]{}, CodePools: map[string]Row[RoomCodePool]{}, Pools: map[string]Row[MatchPool]{},
	}
}

type Change[T any] struct {
	ID               string
	Expected         uint64
	ExpectedIdentity string
	Value            *T
}
type ReceiptChange struct {
	Key   ReceiptKey
	Value Receipt
}

// SessionChange updates the current head and appends evidence, never replaces old evidence.
type SessionChange struct {
	ID                                                      string
	Expected, ExpectedStep, ExpectedServices, ExpectedDeals uint64
	RecordDigest                                            string
	NextWakeAt                                              time.Time
	Head                                                    Session
	Commits                                                 []Commit
	Services                                                []ServiceEvent
	Deals                                                   []fairness.Material
	Segments                                                []AuditSegment
}
type Transaction struct {
	At           time.Time
	Rooms        []Change[Room]
	Sessions     []SessionChange
	Tickets      []Change[Ticket]
	Reservations []Change[Reservation]
	Claims       []Change[Claim]
	Codes        []Change[RoomCode]
	CodePools    []Change[RoomCodePool]
	Pools        []Change[MatchPool]
	Receipts     []ReceiptChange
}
type Hand struct {
	ID                 string
	Number             int
	StartStep, EndStep uint64
	Progress           api.Progress
	Result             []byte
	Changes            map[string]int64
}
type AuditSegment struct {
	Number                                    uint64
	HandID                                    string
	FromStep, HandStartStep, ToStep           uint64
	PreviousDigest, RecordDigest, StateDigest string
}
type LedgerRecord struct {
	Step     uint64
	Position int
	Batch    api.LedgerBatch
}

// Store reads one consistent context and commits all supplied changes atomically.
// Returned and supplied values must not alias adapter-owned memory.
type Store interface {
	Read(context.Context, Query) (*State, error)
	Commit(context.Context, Transaction) error
}

func (key ReceiptKey) MarshalText() ([]byte, error) {
	return json.Marshal([2]string{key.UserID, key.RequestID})
}
func (key *ReceiptKey) UnmarshalText(data []byte) error {
	var parts [2]string
	if err := json.Unmarshal(data, &parts); err != nil {
		return err
	}
	key.UserID = parts[0]
	key.RequestID = parts[1]
	return nil
}
