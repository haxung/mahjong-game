package storage

import (
	"encoding/json"
	"time"

	api "mahjong/pkg/engineapi"
	"mahjong/pkg/fairness"
)

type Member struct {
	Name  string     `json:"name,omitempty"`
	Bot   string     `json:"bot,omitempty"`
	User  string     `json:"user"`
	Seat  api.SeatID `json:"seat"`
	Ready bool       `json:"ready"`
}
type Continuation struct {
	ID        string          `json:"id"`
	Deadline  time.Time       `json:"deadline"`
	Confirmed map[string]bool `json:"confirmed"`
}
type SeatSwap struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
}
type Room struct {
	SeatSwap           *SeatSwap       `json:"seat_swap,omitempty"`
	Continuation       *Continuation   `json:"continuation,omitempty"`
	PresenceSince      time.Time       `json:"presence_since,omitempty"`
	Dissolution        *Dissolution    `json:"dissolution,omitempty"`
	VerificationPolicy string          `json:"verification_policy"`
	ID                 string          `json:"id"`
	Host               string          `json:"host"`
	Kind               string          `json:"kind"`
	JoinCode           string          `json:"join_code,omitempty"`
	Binding            api.Binding     `json:"binding"`
	Members            []Member        `json:"members"`
	SessionID          string          `json:"session_id,omitempty"`
	Status             string          `json:"status"`
	Votes              map[string]bool `json:"votes,omitempty"`
}
type Timer struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Generation uint64    `json:"generation"`
	Deadline   time.Time `json:"deadline"`
}
type Commit struct {
	InitialAccounts []api.Account     `json:"initial_accounts,omitempty"`
	Input           *api.Input        `json:"input,omitempty"`
	Events          []api.Event       `json:"events"`
	Runtime         api.Runtime       `json:"runtime"`
	Timers          []Timer           `json:"timers"`
	Ledger          []api.LedgerBatch `json:"ledger,omitempty"`
	Lifecycle       []api.Lifecycle   `json:"lifecycle,omitempty"`
	Digest          string            `json:"digest"`
}
type ServiceEvent struct {
	Dissolution *DissolutionResult `json:"dissolution,omitempty"`
	Kind        string             `json:"kind"`
	Revision    uint64             `json:"revision"`
	Reason      string             `json:"reason"`
}
type Session struct {
	StoredRecordDigest                string                 `json:"-"`
	StoredRevision, StoredHistoryFrom uint64                 `json:"-"`
	StoredSegments                    []AuditSegment         `json:"-"`
	Checkpoint                        *AuditCheckpoint       `json:"audit_checkpoint,omitempty"`
	ServiceEvents                     []ServiceEvent         `json:"service_events,omitempty"`
	VerificationPolicy                string                 `json:"verification_policy"`
	Deals                             []fairness.Material    `json:"fairness_materials,omitempty"`
	PendingDeal                       string                 `json:"pending_deal,omitempty"`
	ID                                string                 `json:"id"`
	RoomID                            string                 `json:"room_id"`
	Binding                           api.Binding            `json:"binding"`
	Members                           []Member               `json:"members"`
	Start                             api.StartRequest       `json:"start"`
	Revision                          uint64                 `json:"revision"`
	Blob                              api.StateBlob          `json:"blob"`
	Runtime                           api.Runtime            `json:"runtime"`
	Timers                            []Timer                `json:"timers"`
	Accounts                          map[string]api.Account `json:"accounts"`
	Batches                           map[string]bool        `json:"batches"`
	Progress                          *api.Progress          `json:"progress,omitempty"`
	Status                            string                 `json:"status"`
	Result                            json.RawMessage        `json:"result,omitempty"`
	History                           []Commit               `json:"history"`
	SeenDecisions                     map[string]bool        `json:"seen_decisions"`
	SeenEntropy                       map[string]bool        `json:"seen_entropy"`
	SeenContinue                      map[string]bool        `json:"seen_continue"`
}
type Ticket struct {
	ID          string      `json:"ticket_id"`
	User        string      `json:"user"`
	Binding     api.Binding `json:"binding"`
	Entered     time.Time   `json:"entered"`
	Reservation string      `json:"reservation,omitempty"`
	Confirmed   bool        `json:"confirmed"`
}
type Reservation struct {
	ID       string    `json:"id"`
	Users    []string  `json:"users"`
	Deadline time.Time `json:"deadline"`
}
type Receipt struct {
	Hash     string   `json:"hash"`
	Response Response `json:"response"`
}
type Response struct {
	RequestID string          `json:"request_id,omitempty"`
	Code      string          `json:"code"`
	Data      json.RawMessage `json:"data,omitempty"`
}
type AuditCheckpoint struct {
	Version      string `json:"version"`
	RecordDigest string `json:"record_digest"`
	MAC          string `json:"mac"`
}

type DissolutionResult struct {
	Ballot     Dissolution `json:"ballot"`
	Voters     []string    `json:"voters"`
	TotalSeats int         `json:"total_seats"`
	DecidedAt  time.Time   `json:"decided_at"`
}

type Dissolution struct {
	SessionID     string   `json:"session_id"`
	Electorate    []string `json:"electorate"`
	Required      int      `json:"required"`
	PresenceEpoch string   `json:"presence_epoch"`
}

type RoomCode struct {
	RoomID     string    `json:"room_id,omitempty"`
	ReleasedAt time.Time `json:"released_at,omitempty"`
	ReusableAt time.Time `json:"reusable_at,omitempty"`
}

// The affine permutation visits every number once before any released code is reused.
type RoomCodePool struct {
	Next   uint64 `json:"next"`
	Offset uint64 `json:"offset"`
	Step   uint64 `json:"step"`
}
