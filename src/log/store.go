package log

import (
	"bytes"
	"encoding/json"
	"sync"
)

// Store keeps the last max JSON log records in memory.
type Store struct {
	mu       sync.Mutex
	max      int
	records  []json.RawMessage
	observer func(json.RawMessage)
}

// NewStore returns a Store retaining at most max records.
func NewStore(max int) *Store {
	if max < 1 {
		max = 1
	}
	return &Store{max: max}
}

// appendRecordLocked records one JSON line, evicting the oldest at
// capacity. Caller must hold s.mu.
func (s *Store) appendRecordLocked(record json.RawMessage) {
	if len(s.records) == s.max {
		copy(s.records, s.records[1:])
		s.records[len(s.records)-1] = record
	} else {
		s.records = append(s.records, record)
	}
}

// Write implements io.Writer for slog.NewJSONHandler. It only keeps
// complete JSON objects.
func (s *Store) Write(p []byte) (int, error) {
	line := bytes.TrimSpace(p)
	if len(line) == 0 || !json.Valid(line) {
		return len(p), nil
	}
	s.mu.Lock()
	record := append(json.RawMessage(nil), line...)
	s.appendRecordLocked(record)
	observer := s.observer
	s.mu.Unlock()
	if observer != nil {
		observer(record)
	}
	return len(p), nil
}

// SetObserver installs a callback invoked for every accepted JSON record.
// It runs after the store lock is released and must not block.
func (s *Store) SetObserver(observer func(json.RawMessage)) {
	s.mu.Lock()
	s.observer = observer
	s.mu.Unlock()
}

// Recent returns up to limit records, oldest first. limit <= 0 returns all.
func (s *Store) Recent(limit int) []json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > len(s.records) {
		limit = len(s.records)
	}
	out := make([]json.RawMessage, limit)
	copy(out, s.records[len(s.records)-limit:])
	return out
}
