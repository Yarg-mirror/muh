package store

import (
	"database/sql"
	"fmt"
	"log/slog"
	"time"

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
	Message   string `json:"message"`
}


const (
	maxOpenConns  = 16
	busyTimeoutMs = 30000
)
// Open opens (creating if needed) the SQLite database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		slog.Error("failed to open database", "path", path, "error", err)
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	
	// Set connection limits and enable WAL mode
	db.SetMaxOpenConns(maxOpenConns)
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		slog.Error("failed to enable WAL mode", "error", err)
		db.Close()
		return nil, fmt.Errorf("enable WAL mode: %w", err)
	}
	if _, err := db.Exec(fmt.Sprintf("PRAGMA busy_timeout=%d", busyTimeoutMs)); err != nil {
		slog.Error("failed to set busy_timeout", "error", err)
		db.Close()
		return nil, fmt.Errorf("set busy_timeout: %w", err)
	}
	
	if err := createSchema(db); err != nil {
		db.Close()
		slog.Error("failed to create schema", "path", path, "error", err)
		return nil, err
	}
	
	s := &Store{db: db}
	slog.Info("database opened", "path", path)
	return s, nil
}

// Record inserts a non-ping/pong message with its UTC timestamp.
func (s *Store) Record(sender, message string) error {
	const q = "INSERT INTO message (timestamp, sender, message) VALUES (?, ?, ?)"
	_, err := s.db.Exec(q, timestamp(), sender, message)
	if err != nil {
		slog.Error("failed to record message", "sender", sender, "error", err)
		return err
	}
	slog.Debug("message recorded", "sender", sender, "message", message)
	return err
}

// Messages returns all stored messages in timestamp order.
func (s *Store) Messages() ([]Message, error) {
	const q = `SELECT id, timestamp, sender, message
		FROM message 
		ORDER BY timestamp ASC, id ASC`
	rows, err := s.db.Query(q)
	if err != nil {
		slog.Error("failed to query messages", "error", err)
		return nil, fmt.Errorf("query messages: %w", err)
	}
	defer rows.Close()

	out := make([]Message, 0)
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Timestamp, &m.Sender, &m.Message); err != nil {
			slog.Error("failed to scan message", "error", err)
			return nil, fmt.Errorf("scan message: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		slog.Error("rows error after iteration", "error", err)
		return nil, err
	}
	slog.Debug("messages retrieved", "count", len(out))
	return out, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		slog.Error("failed to close database", "error", err)
		return err
	}
	slog.Info("database closed")
	return nil
}

func createSchema(db *sql.DB) error {
	const schema = `CREATE TABLE IF NOT EXISTS message (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		sender TEXT NOT NULL,
		message TEXT NOT NULL
	)`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	slog.Debug("schema created/verified")
	return nil
}

func timestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}