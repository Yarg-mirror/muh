package store

// Deliver marks a message with the given checksum as delivered.
func (s *Store) Deliver(checksum string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const q = "UPDATE message SET delivered = 1 WHERE checksum = ?"
	_, err := s.db.Exec(q, checksum)
	return err
}
