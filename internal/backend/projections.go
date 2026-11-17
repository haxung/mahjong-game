package backend

func (s *Session) service(kind, reason string) {
	s.ServiceEvents = append(s.ServiceEvents, ServiceEvent{Kind: kind, Revision: s.Revision, Reason: reason})
	s.Status = kind
}
func validateServiceEvents(s *Session, ended bool) error {
	status := "running"
	if s.Revision == 0 {
		status = "preparing"
	}
	if ended {
		status = "ended"
	}
	for _, ev := range s.ServiceEvents {
		if ev.Revision > s.Revision || (ev.Kind != "paused" && ev.Kind != "cancelled") || ended {
			return fail("CORRUPT_STATE")
		}
		if err := validateDissolution(s, ev); err != nil {
			return err
		}
		status = ev.Kind
	}
	if s.Status != status {
		return fail("CORRUPT_STATE")
	}
	return nil
}
