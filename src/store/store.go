package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Store persists chat messages in a SQLite database.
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

// Open opens (creating if needed) the SQLite database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if err := createSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// Record inserts a non-ping/pong message with its UTC timestamp.
func (s *Store) Record(sender, message string) error {
	const q = "INSERT INTO message (timestamp, sender, message) VALUES (?, ?, ?)"
	_, err := s.db.Exec(q, timestamp(), sender, message)
	return err
}

// Messages returns all stored messages in chronological order.
func (s *Store) Messages() ([]Message, error) {
	const q = `SELECT id, timestamp, sender, message
		FROM message ORDER BY id ASC`
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, fmt.Errorf("query messages: %w", err)
	}
	defer rows.Close()

	out := make([]Message, 0)
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Timestamp, &m.Sender, &m.Message); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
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
	return nil
}

func timestamp() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05") + "Z"
}
