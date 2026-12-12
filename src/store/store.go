// Package store persists chat messages in SQLite.
package store

import (
	"database/sql"
	"fmt"
	"strings"
	"sync"

	"github.com/Yarg-mirror/muh/src/log"

	_ "modernc.org/sqlite" // driver registration for sql.Open("sqlite", ...)
)

// pragmas keeps WAL, NORMAL synchronous mode and the busy timeout on every
// pooled connection, not only on the first one opened.
const (
	sqliteBusyTimeoutMs = "30000" // 30 seconds in milliseconds
	pragmas             = "_pragma=busy_timeout(" + sqliteBusyTimeoutMs + ")" +
		"&_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)"
)

func dataSourceName(path string) string {
	if strings.Contains(path, "?") {
		return path + "&" + pragmas
	}
	return path + "?" + pragmas
}

type Store struct {
	db      *sql.DB
	writeMu sync.Mutex
}

// Message is a stored chat message.
type Message struct {
	ID          int64         `json:"id"`
	ReceivedAt  string        `json:"received_at"`
	SentAt      string        `json:"sent_at"`
	Sender      string        `json:"sender"`
	Recipient   string        `json:"recipient"`
	SenderID    string        `json:"sender_id"`
	RecipientID string        `json:"recipient_id"`
	Message     string        `json:"message"`
	RawEnvelope []byte        `json:"-"`
	Checksum    string        `json:"checksum"`
	Seq         int64         `json:"seq"`
	Status      MessageStatus `json:"status"`
}

const maxOpenConns = 16

// Open opens (creating if needed) the SQLite database at path.
func Open(path string) (*Store, error) {
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	if err := createSchema(db); err != nil {
		db.Close()
		log.Error("failed to create schema", "path", path, "error", err)
		return nil, err
	}
	log.Info("database opened", "path", path)
	return &Store{db: db}, nil
}

// openDB opens the pool and verifies connectivity. DSN sets WAL,
// synchronous=NORMAL (no fsync per message) and the busy timeout.
func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dataSourceName(path))
	if err != nil {
		log.Error("failed to open database", "path", path, "error", err)
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxOpenConns)
	if err := db.Ping(); err != nil {
		log.Error("failed to open database", "path", path, "error", err)
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, nil
}

func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return log.Fail("close database", err)
	}
	log.Info("database closed")
	return nil
}
