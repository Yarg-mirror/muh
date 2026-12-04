package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/kane/uchat/src/log"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

// Message is a stored chat message.
type Message struct {
	ID        int64  `json:"id"`
	Timestamp string `json:"timestamp"`
	Sender    string `json:"sender"`
	Recipient string `json:"recipient"`
	Message   string `json:"message"`
	Checksum  string `json:"checksum"`
	Delivered bool   `json:"delivered"`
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

// Record inserts a non-ping/pong message with its UTC timestamp.
func (s *Store) Record(sender, recipient, message, checksum string) error {
	const q = `INSERT INTO message
		(timestamp, sender, recipient, message, checksum, delivered)
		VALUES (?, ?, ?, ?, ?, ?)`
	_, err := s.db.Exec(q, timestamp(), sender, recipient, message, checksum, 0)
	if err != nil {
		log.Error("failed to record message", "sender", sender,
			"recipient", recipient, "msg", message, "checksum", checksum, "error", err)
		return err
	}
	log.Debug("message recorded", "sender", sender,
		"recipient", recipient, "checksum", checksum)
	return nil
}

// Messages returns stored messages in timestamp order with
// optional limit and offset pagination. If limit is <= 0,
// all remaining messages are returned.
func (s *Store) Messages(limit, offset int) ([]Message, error) {
	q := `SELECT id, timestamp, sender, recipient, message, checksum, delivered
		FROM message 
		ORDER BY timestamp ASC, id ASC`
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

	out := make([]Message, 0)
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Timestamp, &m.Sender, &m.Recipient,
			&m.Message, &m.Checksum, &m.Delivered); err != nil {
			log.Error("failed to scan message", "error", err)
			return nil, fmt.Errorf("scan message: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		log.Error("rows error after iteration", "error", err)
		return nil, err
	}

	log.Debug("messages retrieved", "count", len(out))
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
	const q = "UPDATE message SET delivered = 1 WHERE checksum = ?"
	_, err := s.db.Exec(q, checksum)
	return err
}

// createSchema creates the message table if it doesn't exist and adds the
// checksum/delivered columns to databases created before those existed.
func createSchema(db *sql.DB) error {
	const schema = `CREATE TABLE IF NOT EXISTS message (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		sender TEXT NOT NULL,
		recipient TEXT NOT NULL DEFAULT '',
		message TEXT NOT NULL,
		checksum TEXT NOT NULL DEFAULT '',
		delivered INTEGER NOT NULL DEFAULT 0
	)`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	migrations := []struct{ column, ddl string }{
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
