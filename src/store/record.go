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

// messageInsert is one message row to insert; grouping the fields
// keeps the same-typed strings order-proof at call sites.
type messageInsert struct {
	sender      string
	recipient   string
	message     string
	checksum    string
	sentAt      string
	rawEnvelope []byte
	senderID    string
	recipientID string
	limbo       bool
}

// Record inserts an outgoing chat message; a non-empty checksum is unique
// and a duplicate is ignored (inserted=false).
func (s *Store) Record(sender, recipient, message, checksum, sentAt string, raw []byte) (Message, bool, error) {
	senderID, recipientID := envelopeIDs(raw)
	return s.insertMessage(messageInsert{
		sender: sender, recipient: recipient, message: message,
		checksum: checksum, sentAt: sentAt, rawEnvelope: raw,
		senderID: senderID, recipientID: recipientID,
	})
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
	return s.insertMessage(messageInsert{
		sender: incoming.Sender, recipient: incoming.Recipient,
		message: incoming.Message, checksum: incoming.Checksum,
		sentAt: incoming.SentAt, rawEnvelope: incoming.RawEnvelope,
		senderID: incoming.SenderID, recipientID: incoming.RecipientID,
		limbo: incoming.Limbo,
	})
}

// insertMessage inserts one row; a non-empty checksum is unique and a
// duplicate is ignored (inserted=false).
func (s *Store) insertMessage(insert messageInsert) (Message, bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	m, err := s.insertMessageRow(insert)
	if handled, resultErr := recordScanResult(err, insert.sender,
		insert.recipient, insert.checksum); handled {
		return Message{}, false, resultErr
	}
	log.Debug("message recorded", "sender", insert.sender,
		"recipient", insert.recipient, "checksum", insert.checksum)
	return m, true, nil
}

func (s *Store) insertMessageRow(insert messageInsert) (Message, error) {
	const query = `INSERT INTO message
		(received_at, sent_at, sender, recipient, message, raw_envelope, checksum, seq, sender_id, recipient_id, status)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE ? = '' OR NOT EXISTS (SELECT 1 FROM message WHERE checksum = ?)
		RETURNING ` + messageColumns
	return scanMessage(s.db.QueryRow(query, timestamp(), insert.sentAt,
		insert.sender, insert.recipient, insert.message, insert.rawEnvelope,
		insert.checksum, envelopeSeq(insert.rawEnvelope), insert.senderID,
		insert.recipientID, insertStatus(insert.limbo),
		insert.checksum, insert.checksum))
}
