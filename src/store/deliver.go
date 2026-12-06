package store

func (s *Store) Deliver(checksum string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const query = "UPDATE message SET delivered = 1 WHERE checksum = ?"
	_, err := s.db.Exec(query, checksum)
	return err
}
