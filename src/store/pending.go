package store

import (
	"database/sql"
	"fmt"

	"github.com/Yarg-mirror/muh/src/log"
)

// OutgoingSeqs returns, per recipient fingerprint, the highest
// emission seq among stored outgoing rows of senderID. It reseeds
// the emission counters after a restart so seq never repeats.
func (s *Store) OutgoingSeqs(senderID string) (map[string]uint64, error) {
	const query = `SELECT recipient_id, MAX(seq) FROM message
		WHERE sender_id = ? AND recipient_id != ''
		GROUP BY recipient_id`
	rows, err := s.db.Query(query, senderID)
	if err != nil {
		return nil, log.Fail("query outgoing seqs", err, "sender_id", senderID)
	}
	defer rows.Close()
	return scanOutgoingSeqs(rows)
}

func scanOutgoingSeqs(rows *sql.Rows) (map[string]uint64, error) {
	seqs := make(map[string]uint64)
	for rows.Next() {
		var recipientID string
		var maxSeq int64
		if err := rows.Scan(&recipientID, &maxSeq); err != nil {
			return nil, fmt.Errorf("scan outgoing seqs: %w", err)
		}
		if maxSeq > 0 {
			seqs[recipientID] = uint64(maxSeq)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scan outgoing seqs: %w", err)
	}
	return seqs, nil
}

// Pending returns undelivered outgoing messages for a recipient key
// fingerprint. Quarantined incoming rows are never replayed.
func (s *Store) Pending(recipientID string) ([]Message, error) {
	const query = `SELECT ` + messageColumns + `
		FROM message
		WHERE status = 'pending' AND checksum != '' AND recipient_id = ?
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

// FailedOutgoingTo returns retry-exhausted outgoing messages for a
// recipient key fingerprint. Incoming rows carry the node's own
// fingerprint as recipient, so the recipient filter selects only
// outgoing rows. They revive at the next handshake with the peer.
func (s *Store) FailedOutgoingTo(recipientID string) ([]Message, error) {
	const query = `SELECT ` + messageColumns + `
		FROM message
		WHERE status = 'failed' AND checksum != '' AND recipient_id = ?
		ORDER BY received_at ASC, id ASC`
	rows, err := s.db.Query(query, recipientID)
	if err != nil {
		return nil, log.Fail("query failed outgoing messages", err,
			"recipient_id", recipientID)
	}
	defer rows.Close()

	out, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	return out, nil
}
