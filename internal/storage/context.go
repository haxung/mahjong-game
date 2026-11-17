package storage

// ValidateContext checks the cross-row relationships materialized by scoped readers.
func ValidateContext(state *State) error {
	for id, row := range state.Rooms {
		if row.Value == nil {
			continue
		}
		if session, selected := state.Sessions[row.Value.SessionID]; row.Value.SessionID != "" && selected {
			if session.Value == nil || session.Value.RoomID != id {
				return ErrCorrupt
			}
		}
		for _, member := range row.Value.Members {
			claim := state.Claims[member.User].Value
			if claim == nil || claim.RoomID != id || claim.TicketID != "" {
				return ErrCorrupt
			}
		}
	}
	for code, row := range state.Codes {
		if row.Value == nil {
			continue
		}
		value := row.Value
		if value.RoomID != "" {
			room := state.Rooms[value.RoomID].Value
			if room == nil || room.Kind != "friend" || room.JoinCode != code || !value.ReleasedAt.IsZero() || !value.ReusableAt.IsZero() {
				return ErrCorrupt
			}
		}
	}
	for user, row := range state.Tickets {
		if row.Value == nil {
			continue
		}
		claim := state.Claims[user].Value
		if claim == nil || claim.TicketID != row.Value.ID || claim.RoomID != "" {
			return ErrCorrupt
		}
		if row.Value.Reservation != "" {
			res := state.Reservations[row.Value.Reservation].Value
			if res == nil {
				return ErrCorrupt
			}
			found := false
			for _, u := range res.Users {
				if u == user {
					found = true
				}
			}
			if !found {
				return ErrCorrupt
			}
		}
	}
	for user, row := range state.Claims {
		if row.Value == nil {
			continue
		}
		claim := row.Value
		if claim.RoomID != "" {
			room := state.Rooms[claim.RoomID].Value
			if room == nil {
				return ErrCorrupt
			}
			found := false
			for _, m := range room.Members {
				if m.User == user {
					found = true
				}
			}
			if !found {
				return ErrCorrupt
			}
		}
		if claim.TicketID != "" {
			ticket := state.Tickets[user].Value
			if ticket == nil || ticket.ID != claim.TicketID {
				return ErrCorrupt
			}
		}
	}
	return nil
}
