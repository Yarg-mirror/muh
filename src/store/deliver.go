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
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const query = "UPDATE message SET status = 'failed' WHERE checksum = ? AND checksum != '' AND status IN ('pending', 'failed')"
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
