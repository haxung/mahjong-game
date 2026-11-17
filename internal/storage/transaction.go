package storage

import "time"

// OwnTransaction normalizes indexed timestamps without changing signed engine payloads.
func OwnTransaction(tx Transaction) (Transaction, error) {
	owned, err := Clone(tx)
	if err != nil {
		return Transaction{}, err
	}
	times := []time.Time{owned.At}
	for i := range owned.Rooms {
		if value := owned.Rooms[i].Value; value != nil {
			times = append(times, value.PresenceSince)
			if value.Continuation != nil {
				times = append(times, value.Continuation.Deadline)
			}
		}
	}
	for i := range owned.Tickets {
		if value := owned.Tickets[i].Value; value != nil {
			value.Entered = value.Entered.UTC()
			times = append(times, value.Entered)
		}
	}
	for i := range owned.Reservations {
		if value := owned.Reservations[i].Value; value != nil {
			value.Deadline = value.Deadline.UTC()
			times = append(times, value.Deadline)
		}
	}
	for i := range owned.Codes {
		if value := owned.Codes[i].Value; value != nil {
			value.ReleasedAt = value.ReleasedAt.UTC()
			value.ReusableAt = value.ReusableAt.UTC()
			times = append(times, value.ReleasedAt, value.ReusableAt)
		}
	}
	for _, value := range owned.Sessions {
		times = append(times, value.NextWakeAt)
	}
	for _, at := range times {
		if !TimestampValid(at) {
			return Transaction{}, ErrInvalidMutation
		}
	}
	return owned, nil
}
func TimestampValid(at time.Time) bool { return at.IsZero() || time.Unix(0, at.UnixNano()).Equal(at) }
func Timestamp(at time.Time) int64 {
	if at.IsZero() {
		return 0
	}
	return at.UTC().UnixNano()
}
