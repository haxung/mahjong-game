package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"reflect"

	api "mahjong/pkg/engineapi"
)

func Clone[T any](value T) (T, error) {
	var out T
	wire, err := json.Marshal(value)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(wire, &out)
	return out, err
}

// SessionHead excludes independently persisted evidence and reconstructed indexes.
func SessionHead(s *Session) Session {
	head := *s
	head.History = nil
	head.Deals = nil
	head.ServiceEvents = nil
	head.Accounts = nil
	head.Batches = nil
	head.SeenDecisions = nil
	head.SeenEntropy = nil
	head.SeenContinue = nil
	return head
}

func RebuildIndexes(s *Session) error {
	s.Batches = map[string]bool{}
	s.SeenDecisions = map[string]bool{}
	s.SeenEntropy = map[string]bool{}
	s.SeenContinue = map[string]bool{}
	for _, record := range s.History {
		for _, decision := range record.Runtime.Decisions {
			s.SeenDecisions[decision.ID] = true
		}
		if record.Runtime.Continue != nil {
			s.SeenContinue[record.Runtime.Continue.ID] = true
		}
		if record.Input != nil && record.Input.Entropy != nil {
			s.SeenEntropy[record.Input.Entropy.RequestID] = true
		}
		for _, batch := range record.Ledger {
			if s.Batches[batch.ID] {
				return ErrCorrupt
			}
			s.Batches[batch.ID] = true
		}
	}
	return nil
}

func SameJSON(a, b any) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}

func ApplyAccounts(accounts map[string]api.Account, record Commit) error {
	for _, account := range record.InitialAccounts {
		if _, ok := accounts[account.ID]; ok || account.ID == "" || account.Unit == "" {
			return ErrCorrupt
		}
		accounts[account.ID] = account
	}
	for _, batch := range record.Ledger {
		for _, tr := range batch.Transfers {
			from, ok := accounts[tr.From]
			to, ok2 := accounts[tr.To]
			if !ok || !ok2 || from.ID == to.ID || tr.Amount < 0 || from.Unit != batch.Unit || to.Unit != batch.Unit {
				return ErrCorrupt
			}
			if from.Balance < math.MinInt64+tr.Amount || to.Balance > math.MaxInt64-tr.Amount {
				return ErrCorrupt
			}
			from.Balance -= tr.Amount
			to.Balance += tr.Amount
			accounts[from.ID] = from
			accounts[to.ID] = to
		}
	}
	return nil
}

func ProjectHands(history []Commit) ([]Hand, error) { return AdvanceHands(nil, history, 0) }
func AdvanceHands(existing []Hand, history []Commit, from uint64) ([]Hand, error) {
	out := append([]Hand{}, existing...)
	active := -1
	seen := map[string]bool{}
	for i, hand := range out {
		seen[hand.ID] = true
		if hand.EndStep == 0 {
			if active >= 0 {
				return nil, ErrCorrupt
			}
			active = i
			changes := map[string]int64{}
			for key, value := range hand.Changes {
				changes[key] = value
			}
			out[i].Changes = changes
		}
	}
	for i, record := range history {
		step := from + uint64(i+1)
		for _, life := range record.Lifecycle {
			if life.Kind != "hand_started" {
				continue
			}
			if active >= 0 || life.Progress == nil || life.Progress.HandID == "" || seen[life.Progress.HandID] {
				return nil, ErrCorrupt
			}
			seen[life.Progress.HandID] = true
			out = append(out, Hand{ID: life.Progress.HandID, Number: len(out) + 1, StartStep: step, Progress: *life.Progress, Changes: map[string]int64{}})
			active = len(out) - 1
		}
		if active >= 0 {
			hand := &out[active]
			for _, batch := range record.Ledger {
				for _, tr := range batch.Transfers {
					if tr.Amount < 0 || hand.Changes[tr.From] < math.MinInt64+tr.Amount || hand.Changes[tr.To] > math.MaxInt64-tr.Amount {
						return nil, ErrCorrupt
					}
					hand.Changes[tr.From] -= tr.Amount
					hand.Changes[tr.To] += tr.Amount
				}
			}
		}
		for _, life := range record.Lifecycle {
			if life.Kind != "hand_ended" {
				continue
			}
			if active < 0 || life.Progress != nil && life.Progress.HandID != out[active].ID {
				return nil, ErrCorrupt
			}
			out[active].EndStep = step
			out[active].Result = append([]byte(nil), life.Result...)
			active = -1
		}
	}
	return out, nil
}

func ValidateSessionProjection(row SessionRow) error {
	s := row.Value
	if s == nil || uint64(len(s.History)) != s.Revision || row.HistoryFrom != 0 {
		return ErrCorrupt
	}
	accounts := map[string]api.Account{}
	initial := map[string]api.Account{}
	var ledger []LedgerRecord
	for i, record := range s.History {
		if err := ApplyAccounts(accounts, record); err != nil {
			return err
		}
		for _, account := range record.InitialAccounts {
			initial[account.ID] = account
		}
		for j, batch := range record.Ledger {
			ledger = append(ledger, LedgerRecord{Step: uint64(i + 1), Position: j, Batch: batch})
		}
	}
	if len(initial) != len(row.InitialAccounts) || len(initial) > 0 && !reflect.DeepEqual(initial, row.InitialAccounts) {
		return ErrCorrupt
	}
	if !reflect.DeepEqual(accounts, s.Accounts) || !SameJSON(ledger, row.Ledger) {
		return ErrCorrupt
	}
	hands, err := ProjectHands(s.History)
	if err != nil {
		return err
	}
	if !SameJSON(hands, row.Hands) {
		return ErrCorrupt
	}
	return RebuildIndexes(s)
}

func BindingID(binding api.Binding) string {
	data, _ := json.Marshal(binding)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// MaterialPending includes the first deal, before the engine has produced Runtime.
func MaterialPending(s *Session) bool {
	return s.Status == "preparing" && s.PendingDeal != "" || s.Status == "running" && s.Runtime.Entropy != nil
}
