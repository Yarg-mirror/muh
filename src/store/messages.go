package store

import (
	"database/sql"
	"fmt"

	"github.com/kane/uchat/src/log"
)

// messageColumns is the column list selected by every message query.
const messageColumns = "id, received_at, sent_at, sender, recipient, message, " +
	"raw_envelope, checksum, delivered, failed"

// Messages returns stored messages in timestamp order with
// optional limit and offset pagination. If limit is <= 0,
// all remaining messages are returned.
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
		log.Error("failed to query messages", "error", err)
		return nil, fmt.Errorf("query messages: %w", err)
	}
	defer rows.Close()

	out, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	log.Debug("messages retrieved", "count", len(out))
	return out, nil
}

func buildMessagesQuery(limit, offset int, descending bool) (string, []any) {
	direction := "ASC"
	if descending {
		direction = "DESC"
	}
	query := `SELECT ` + messageColumns + `
		FROM message
		ORDER BY received_at ` + direction + `, id ` + direction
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
	var m Message
	if err := row.Scan(&m.ID, &m.ReceivedAt, &m.SentAt, &m.Sender,
		&m.Recipient, &m.Message, &m.RawEnvelope, &m.Checksum,
		&m.Delivered, &m.Failed); err != nil {
		return Message{}, fmt.Errorf("scan message: %w", err)
	}
	return m, nil
}
