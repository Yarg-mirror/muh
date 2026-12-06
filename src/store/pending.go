package store

import (
	"fmt"

	"github.com/kane/uchat/src/log"
)

// Pending returns undelivered outgoing messages for a peer. The recipient
// may have been stored as the peer name or as its address.
func (s *Store) Pending(sender, recipient, address string) ([]Message, error) {
	const query = `SELECT id, received_at, sent_at, sender, recipient, message,
		raw_envelope, checksum, delivered
		FROM message
		WHERE delivered = 0 AND checksum <> '' AND sender = ?
			AND (recipient = ? OR recipient = ?)
		ORDER BY received_at ASC, id ASC`
	rows, err := s.db.Query(query, sender, recipient, address)
	if err != nil {
		log.Error("failed to query pending messages", "sender", sender,
			"recipient", recipient, "error", err)
		return nil, fmt.Errorf("query pending messages: %w", err)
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
