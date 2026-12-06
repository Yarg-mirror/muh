package store

import (
	"database/sql"
	"errors"

	"github.com/kane/uchat/src/log"
)

// Record inserts a chat message with its reception time, envelope timestamp
// and raw envelope. A non-empty checksum is unique: a duplicate is ignored
// and reported by inserted=false.
func (s *Store) Record(sender, recipient, message, checksum, sentAt string, raw []byte) (Message, bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const query = `INSERT INTO message
		(received_at, sent_at, sender, recipient, message, raw_envelope, checksum, delivered)
		SELECT ?, ?, ?, ?, ?, ?, ?, 0
		WHERE ? = '' OR NOT EXISTS (SELECT 1 FROM message WHERE checksum = ?)
		RETURNING id, received_at, sent_at, sender, recipient, message,
			raw_envelope, checksum, delivered`
	var m Message
	err := s.db.QueryRow(query, timestamp(), sentAt, sender, recipient, message, raw,
		checksum, checksum, checksum).Scan(
		&m.ID, &m.ReceivedAt, &m.SentAt, &m.Sender, &m.Recipient,
		&m.Message, &m.RawEnvelope, &m.Checksum, &m.Delivered)
	if errors.Is(err, sql.ErrNoRows) {
		log.Debug("duplicate message ignored", "sender", sender,
			"recipient", recipient, "checksum", checksum)
		return Message{}, false, nil
	}
	if err != nil {
		log.Error("failed to record message", "sender", sender,
			"recipient", recipient, "msg", message, "checksum", checksum, "error", err)
		return Message{}, false, err
	}
	log.Debug("message recorded", "sender", sender,
		"recipient", recipient, "checksum", checksum)
	return m, true, nil
}
