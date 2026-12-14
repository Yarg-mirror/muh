package store

func (s *Store) Deliver(checksum string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const query = "UPDATE message SET status = 'delivered' WHERE checksum = ? AND checksum != '' AND status != 'quarantined'"
	_, err := s.db.Exec(query, checksum)
	return err
}

// Fail marks an undelivered message as abandoned after retry exhaustion.
// It reports whether the row changed, so a late ACK wins over failure.
func (s *Store) Fail(checksum string) (bool, error) {
	const query = "UPDATE message SET status = 'failed' WHERE checksum = ? AND checksum != '' AND status IN ('pending', 'failed')"
	return s.transitionStatus(checksum, query)
}

// Revive moves a retry-exhausted message back to pending so the
// next handshake with its recipient replays it. It reports
// whether the row changed.
func (s *Store) Revive(checksum string) (bool, error) {
	const query = "UPDATE message SET status = 'pending' WHERE checksum = ? AND checksum != '' AND status = 'failed'"
	return s.transitionStatus(checksum, query)
}

func (s *Store) transitionStatus(checksum, query string) (bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	result, err := s.db.Exec(query, checksum)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return changed > 0, nil
}
