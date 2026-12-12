package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
)

// timestampLayout forces a 9-digit fraction so stored timestamps
// sort lexicographically in chronological order (RFC3339Nano trims
// trailing zeros, breaking order within the same second).
const timestampLayout = "2006-01-02T15:04:05.000000000Z07:00"

func formatTimestamp(moment time.Time) string {
	return moment.UTC().Format(timestampLayout)
}

func timestamp() string {
	return formatTimestamp(time.Now())
}

// recordScanResult maps a Record scan error: duplicates are ignored,
// other failures logged and returned; handled=false only when err is nil.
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

// Record inserts an outgoing chat message; a non-empty checksum is unique
// and a duplicate is ignored (inserted=false).
func (s *Store) Record(sender, recipient, message, checksum, sentAt string, raw []byte) (Message, bool, error) {
	senderID, recipientID := envelopeIDs(raw)
	return s.insertMessage(sender, recipient, message, checksum, sentAt, raw,
		senderID, recipientID, false)
}

// IncomingMessage is a received MSG whose sender and recipient key
// fingerprints were authenticated by the mesh. Header IDs are
// informational and never trusted here.
type IncomingMessage struct {
	SenderID    string
	RecipientID string
	Sender      string
	Recipient   string
	Message     string
	Checksum    string
	SentAt      string
	RawEnvelope []byte
	Limbo       bool
}

// RecordIncoming inserts a received MSG with its authenticated key IDs.
func (s *Store) RecordIncoming(incoming IncomingMessage) (Message, bool, error) {
	return s.insertMessage(incoming.Sender, incoming.Recipient, incoming.Message,
		incoming.Checksum, incoming.SentAt, incoming.RawEnvelope,
		incoming.SenderID, incoming.RecipientID, incoming.Limbo)
}

// insertMessage inserts one row; a non-empty checksum is unique and a
// duplicate is ignored (inserted=false).
func (s *Store) insertMessage(sender, recipient, message, checksum, sentAt string, raw []byte, senderID, recipientID string, limbo bool) (Message, bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const query = `INSERT INTO message
		(received_at, sent_at, sender, recipient, message, raw_envelope, checksum, seq, sender_id, recipient_id, status)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE ? = '' OR NOT EXISTS (SELECT 1 FROM message WHERE checksum = ?)
		RETURNING ` + messageColumns
	m, err := scanMessage(s.db.QueryRow(query, timestamp(), sentAt, sender, recipient, message, raw,
		checksum, envelopeSeq(raw), senderID, recipientID, insertStatus(limbo),
		checksum, checksum))
	if handled, resultErr := recordScanResult(err, sender, recipient, checksum); handled {
		return Message{}, false, resultErr
	}
	log.Debug("message recorded", "sender", sender,
		"recipient", recipient, "checksum", checksum)
	return m, true, nil
}
