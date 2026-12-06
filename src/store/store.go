package store

import (
	"database/sql"
	"fmt"
	"sync"

	"github.com/kane/uchat/src/log"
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

// Close closes the database.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		log.Error("failed to close database", "error", err)
		return err
	}
	log.Info("database closed")
	return nil
}
