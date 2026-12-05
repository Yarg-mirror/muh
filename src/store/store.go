package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kane/uchat/src/log"

	_ "modernc.org/sqlite"
)

type Store struct {
	db      *sql.DB
	writeMu sync.Mutex
}

// Message is a stored chat message.
type Message struct {
	ID          int64  `json:"id"`
	ReceivedAt  string `json:"received_at"`
	SentAt      string `json:"sent_at"`
	Sender      string `json:"sender"`
	Recipient   string `json:"recipient"`
	Message     string `json:"message"`
	RawEnvelope []byte `json:"-"`
	Checksum    string `json:"checksum"`
	Delivered   bool   `json:"delivered"`
}

const maxOpenConns = 16

// Open opens (creating if needed) the SQLite database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		log.Error("failed to open database", "path", path, "error", err)
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	// Set connection limits and enable WAL mode
	db.SetMaxOpenConns(maxOpenConns)
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		log.Error("failed to enable WAL mode", "error", err)
		db.Close()
		return nil, fmt.Errorf("enable WAL mode: %w", err)
	}
	// WAL with NORMAL avoids a full fsync on every committed message while
	// keeping the database crash-safe at process level. A power loss can lose
	// the most recent transactions.
	if _, err := db.Exec("PRAGMA synchronous=NORMAL"); err != nil {
		log.Error("failed to set synchronous mode", "error", err)
		db.Close()
		return nil, fmt.Errorf("set synchronous mode: %w", err)
	}
	if _, err := db.Exec("PRAGMA busy_timeout=30000"); err != nil {
		log.Error("failed to set busy_timeout", "error", err)
		db.Close()
		return nil, fmt.Errorf("set busy_timeout: %w", err)
	}

	if err := createSchema(db); err != nil {
		db.Close()
		log.Error("failed to create schema", "path", path, "error", err)
		return nil, err
	}

	s := &Store{db: db}
	log.Info("database opened", "path", path)
	return s, nil
}

// Record inserts a chat message with its reception time, envelope timestamp
// and raw envelope. A non-empty checksum is unique: a duplicate is ignored
// and reported by inserted=false.
func (s *Store) Record(sender, recipient, message, checksum, sentAt string, raw []byte) (Message, bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const q = `INSERT INTO message
		(received_at, sent_at, sender, recipient, message, raw_envelope, checksum, delivered)
		SELECT ?, ?, ?, ?, ?, ?, ?, 0
		WHERE ? = '' OR NOT EXISTS (SELECT 1 FROM message WHERE checksum = ?)
		RETURNING id, received_at, sent_at, sender, recipient, message,
			raw_envelope, checksum, delivered`
	var m Message
	err := s.db.QueryRow(q, timestamp(), sentAt, sender, recipient, message, raw,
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

// Messages returns stored messages in timestamp order with
// optional limit and offset pagination. If limit is <= 0,
// all remaining messages are returned.
func (s *Store) Messages(limit, offset int) ([]Message, error) {
	q := `SELECT id, received_at, sent_at, sender, recipient, message,
		raw_envelope, checksum, delivered
		FROM message
		ORDER BY received_at ASC, id ASC`
	var args []any
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	if offset > 0 {
		q += " OFFSET ?"
		args = append(args, offset)
	}

	rows, err := s.db.Query(q, args...)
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

// Pending returns undelivered outgoing messages for a peer. The recipient
// may have been stored as the peer name or as its address.
func (s *Store) Pending(sender, recipient, address string) ([]Message, error) {
	const q = `SELECT id, received_at, sent_at, sender, recipient, message,
		raw_envelope, checksum, delivered
		FROM message
		WHERE delivered = 0 AND checksum <> '' AND sender = ?
			AND (recipient = ? OR recipient = ?)
		ORDER BY received_at ASC, id ASC`
	rows, err := s.db.Query(q, sender, recipient, address)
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

func scanMessages(rows *sql.Rows) ([]Message, error) {
	out := make([]Message, 0)
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.ReceivedAt, &m.SentAt, &m.Sender,
			&m.Recipient, &m.Message, &m.RawEnvelope, &m.Checksum,
			&m.Delivered); err != nil {
			log.Error("failed to scan message", "error", err)
			return nil, fmt.Errorf("scan message: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		log.Error("rows error after iteration", "error", err)
		return nil, fmt.Errorf("scan messages: %w", err)
	}
	return out, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		log.Error("failed to close database", "error", err)
		return err
	}
	log.Info("database closed")
	return nil
}

// Deliver marks a message with the given checksum as delivered.
func (s *Store) Deliver(checksum string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const q = "UPDATE message SET delivered = 1 WHERE checksum = ?"
	_, err := s.db.Exec(q, checksum)
	return err
}

// createSchema creates the message table if it doesn't exist and migrates
// databases created before envelope timestamps and raw envelopes existed.
func createSchema(db *sql.DB) error {
	const schema = `CREATE TABLE IF NOT EXISTS message (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		received_at TEXT NOT NULL,
		sent_at TEXT NOT NULL DEFAULT '',
		sender TEXT NOT NULL,
		recipient TEXT NOT NULL DEFAULT '',
		message TEXT NOT NULL,
		raw_envelope BLOB,
		checksum TEXT NOT NULL DEFAULT '',
		delivered INTEGER NOT NULL DEFAULT 0
	)`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}

	hasReceivedAt, err := hasColumn(db, "received_at")
	if err != nil {
		return err
	}
	if !hasReceivedAt {
		hasTimestamp, err := hasColumn(db, "timestamp")
		if err != nil {
			return err
		}
		if hasTimestamp {
			if _, err := db.Exec(
				"ALTER TABLE message RENAME COLUMN timestamp TO received_at",
			); err != nil {
				return fmt.Errorf("rename timestamp column: %w", err)
			}
		} else if _, err := db.Exec(
			"ALTER TABLE message ADD COLUMN received_at TEXT NOT NULL DEFAULT ''",
		); err != nil {
			return fmt.Errorf("add column received_at: %w", err)
		}
	}

	migrations := []struct{ column, ddl string }{
		{"sent_at", "ALTER TABLE message ADD COLUMN sent_at TEXT NOT NULL DEFAULT ''"},
		{"raw_envelope", "ALTER TABLE message ADD COLUMN raw_envelope BLOB"},
		{"checksum", "ALTER TABLE message ADD COLUMN checksum TEXT NOT NULL DEFAULT ''"},
		{"delivered", "ALTER TABLE message ADD COLUMN delivered INTEGER NOT NULL DEFAULT 0"},
		{"recipient", "ALTER TABLE message ADD COLUMN recipient TEXT NOT NULL DEFAULT ''"},
	}
	for _, m := range migrations {
		existed, err := hasColumn(db, m.column)
		if err != nil {
			return err
		}
		if existed {
			continue
		}
		if _, err := db.Exec(m.ddl); err != nil {
			return fmt.Errorf("add column %s: %w", m.column, err)
		}
	}

	indexes := []string{
		"CREATE INDEX IF NOT EXISTS idx_message_checksum ON message(checksum)",
		"CREATE INDEX IF NOT EXISTS idx_message_pending ON message(sender, delivered, recipient)",
	}
	for _, index := range indexes {
		if _, err := db.Exec(index); err != nil {
			return fmt.Errorf("create message index: %w", err)
		}
	}
	log.Debug("schema created/verified")
	return nil
}

// hasColumn reports whether the message table has the given column.
func hasColumn(db *sql.DB, column string) (bool, error) {
	rows, err := db.Query("PRAGMA table_info(message)")
	if err != nil {
		return false, fmt.Errorf("inspect message table: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid, notNull, pk int
			name, colType    string
			defaultValue     sql.NullString
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultValue, &pk); err != nil {
			return false, fmt.Errorf("scan table_info: %w", err)
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func timestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
