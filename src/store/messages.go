package store

import (
	"database/sql"
	"encoding/hex"
	"fmt"

	"github.com/Yarg-mirror/muh/src/envelope"

	"github.com/Yarg-mirror/muh/src/log"
)

// messageColumns is the column list selected by every message query.
const messageColumns = "id, received_at, sent_at, sender, recipient, message, " +
	"raw_envelope, checksum, delivered, failed, seq, sender_id, recipient_id"

// Messages returns stored messages in timestamp order, paginated by
// limit/offset; a non-positive limit returns all remaining.
func (s *Store) Messages(limit, offset int) ([]Message, error) {
	return s.messages(limit, offset, false)
}

// MessagesDesc returns stored messages newest first with the same pagination
// rules as Messages.
func (s *Store) MessagesDesc(limit, offset int) ([]Message, error) {
	return s.messages(limit, offset, true)
}

func (s *Store) messages(limit, offset int, descending bool) ([]Message, error) {
	query, args := buildMessagesQuery(limit, offset, descending)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, log.Fail("query messages", err)
	}
	defer rows.Close()

	out, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func appendMessagesLimit(query string, limit, offset int) (string, []any) {
	var args []any
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	} else if offset > 0 {
		// SQLite requires LIMIT when OFFSET is present.
		query += " LIMIT -1"
	}
	if offset > 0 {
		query += " OFFSET ?"
		args = append(args, offset)
	}
	return query, args
}

func buildMessagesQuery(limit, offset int, descending bool) (string, []any) {
	direction := "ASC"
	if descending {
		direction = "DESC"
	}
	query := `SELECT ` + messageColumns + `
		FROM message
		ORDER BY received_at ` + direction + `, id ` + direction
	query, args := appendMessagesLimit(query, limit, offset)
	return query, args
}

func scanMessages(rows *sql.Rows) ([]Message, error) {
	out := make([]Message, 0)
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			log.Error("failed to scan message", "error", err)
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		log.Error("rows error after iteration", "error", err)
		return nil, fmt.Errorf("scan messages: %w", err)
	}
	return out, nil
}

// scanMessage scans one row in messageColumns order. Single source for the
// column order shared by Record and the SELECT queries.
func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var msg Message
	if err := row.Scan(&msg.ID, &msg.ReceivedAt, &msg.SentAt, &msg.Sender,
		&msg.Recipient, &msg.Message, &msg.RawEnvelope, &msg.Checksum,
		&msg.Delivered, &msg.Failed, &msg.Seq,
		&msg.SenderID, &msg.RecipientID); err != nil {
		return Message{}, fmt.Errorf("scan message: %w", err)
	}
	return msg, nil
}

// envelopeSeq returns the sequence carried by a raw envelope, or zero
// when the bytes are empty or not a valid envelope.
func envelopeSeq(raw []byte) int64 {
	if len(raw) == 0 {
		return 0
	}
	env := &envelope.Envelope{}
	if err := env.UnmarshalBinary(raw); err != nil {
		return 0
	}
	return int64(env.Seq)
}

// envelopeIDs returns the key fingerprints carried by a raw envelope
// header, or empty strings when the bytes are unusable.
func envelopeIDs(raw []byte) (string, string) {
	if len(raw) == 0 {
		return "", ""
	}
	env := &envelope.Envelope{}
	if err := env.UnmarshalBinary(raw); err != nil {
		return "", ""
	}
	return hex.EncodeToString(env.SenderID[:]), hex.EncodeToString(env.RecipientID[:])
}
