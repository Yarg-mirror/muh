package store

import "github.com/Yarg-mirror/muh/src/log"

// Pending returns undelivered outgoing messages for a recipient key
// fingerprint.
func (s *Store) Pending(recipientID string) ([]Message, error) {
	const query = `SELECT ` + messageColumns + `
		FROM message
		WHERE delivered = 0 AND failed = 0 AND checksum <> ''
			AND recipient_id = ?
		ORDER BY received_at ASC, id ASC`
	rows, err := s.db.Query(query, recipientID)
	if err != nil {
		return nil, log.Fail("query pending messages", err,
			"recipient_id", recipientID)
	}
	defer rows.Close()

	out, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	return out, nil
}
