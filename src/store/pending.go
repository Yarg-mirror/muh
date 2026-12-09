package store

import "github.com/kane/uchat/src/log"

// Pending returns undelivered outgoing messages for a peer. The recipient
// may have been stored as the peer name or as its address.
func (s *Store) Pending(sender, recipient, address string) ([]Message, error) {
	const query = `SELECT ` + messageColumns + `
		FROM message
		WHERE delivered = 0 AND failed = 0 AND checksum <> '' AND sender = ?
			AND (recipient = ? OR recipient = ?)
		ORDER BY received_at ASC, id ASC`
	rows, err := s.db.Query(query, sender, recipient, address)
	if err != nil {
		return nil, log.Fail("query pending messages", err,
			"sender", sender, "recipient", recipient)
	}
	defer rows.Close()

	out, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	log.Debug("pending messages retrieved", "sender", sender,
		"recipient", recipient, "count", len(out))
	return out, nil
}
