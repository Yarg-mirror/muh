// Package store persists chat messages in SQLite.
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
	// WAL with NORMAL avoids a full fsync on every committed message while
	// keeping the database crash-safe at process level. A power loss can lose
	// the most recent transactions.
	pragmas := []struct{ label, query string }{
		{"enable WAL mode", "PRAGMA journal_mode=WAL"},
		{"set synchronous mode", "PRAGMA synchronous=NORMAL"},
		{"set busy_timeout", "PRAGMA busy_timeout=30000"},
	}
	for _, pragma := range pragmas {
		if _, err := db.Exec(pragma.query); err != nil {
			log.Error("failed to "+pragma.label, "error", err)
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma.label, err)
		}
	}

	if err := createSchema(db); err != nil {
		db.Close()
		log.Error("failed to create schema", "path", path, "error", err)
		return nil, err
	}

	messageStore := &Store{db: db}
	log.Info("database opened", "path", path)
	return messageStore, nil
}

func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		log.Error("failed to close database", "error", err)
		return err
	}
	log.Info("database closed")
	return nil
}
