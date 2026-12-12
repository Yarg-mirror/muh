package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
)

func timestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// recordScanResult maps a Record scan error to its result: duplicates
// are ignored, other failures are logged and returned. handled is
// false only when err is nil.
func recordScanResult(err error, sender, recipient, checksum string) (handled bool, resultErr error) {
	if errors.Is(err, sql.ErrNoRows) {
		log.Debug("duplicate message ignored", "sender", sender,
			"recipient", recipient, "checksum", checksum)
		return true, nil
	}
	if err != nil {
		log.Error("failed to record message", "sender", sender,
			"recipient", recipient, "checksum", checksum, "error", err)
		return true, err
	}
	return false, nil
}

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
		RETURNING ` + messageColumns
	m, err := scanMessage(s.db.QueryRow(query, timestamp(), sentAt, sender, recipient, message, raw,
		checksum, checksum, checksum))
	if handled, resultErr := recordScanResult(err, sender, recipient, checksum); handled {
		return Message{}, false, resultErr
	}
	log.Debug("message recorded", "sender", sender,
		"recipient", recipient, "checksum", checksum)
	return m, true, nil
}
