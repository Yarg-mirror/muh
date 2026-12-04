package store_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/kane/uchat/src/store"

	_ "modernc.org/sqlite"
)

func TestStoreOpenAndClose(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer st.Close()

	// Verify store is not nil
	if st == nil {
		t.Fatalf("store is nil")
	}

	// Close
	if err := st.Close(); err != nil {
		t.Fatalf("failed to close store: %v", err)
	}
}

func TestStoreRecordAndMessages(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer st.Close()

	// Record message
	if err := st.Record("alice", "bob", "hello", "abc123"); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	// Read messages
	msgs, err := st.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}

	if len(msgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(msgs))
	}
	if msgs[0].Sender != "alice" || msgs[0].Recipient != "bob" ||
		msgs[0].Message != "hello" {
		t.Fatalf("unexpected message: %+v", msgs[0])
	}
}

func TestStoreRecordsAllMessages(t *testing.T) {
	// Store records everything; filtering is done in server.recordIfChat
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer st.Close()

	// Record multiple messages
	for i := 0; i < 5; i++ {
		if err := st.Record("alice", "bob", "message", "abc123"); err != nil {
			t.Fatalf("record failed: %v", err)
		}
	}

	msgs, err := st.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}

	if len(msgs) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(msgs))
	}
}

func TestStoreDeliverMarksMessage(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer st.Close()

	if err := st.Record("alice", "bob", "hello", "abc123"); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	msgs, err := st.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if msgs[0].Checksum != "abc123" {
		t.Fatalf("expected checksum abc123, got %q", msgs[0].Checksum)
	}
	if msgs[0].Delivered {
		t.Fatalf("message must start with delivered=false")
	}

	if err := st.Deliver("abc123"); err != nil {
		t.Fatalf("deliver failed: %v", err)
	}
	msgs, err = st.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if !msgs[0].Delivered {
		t.Fatalf("message must be delivered after Deliver")
	}
}

func TestStoreMigratesLegacySchema(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	const legacySchema = `CREATE TABLE message (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		sender TEXT NOT NULL,
		message TEXT NOT NULL
	)`
	if _, err := db.Exec(legacySchema); err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	const insert = "INSERT INTO message (timestamp, sender, message) VALUES (?, ?, ?)"
	if _, err := db.Exec(insert, "2026-01-01T00:00:00Z", "old", "legacy"); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open migrated store: %v", err)
	}
	defer st.Close()

	if err := st.Record("bob", "alice", "hi", "def456"); err != nil {
		t.Fatalf("record on migrated store: %v", err)
	}
	msgs, err := st.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0].Delivered || msgs[0].Checksum != "" || msgs[0].Recipient != "" {
		t.Fatalf("legacy row should default to checksum=\"\", recipient=\"\", delivered=false: %+v", msgs[0])
	}
	if msgs[1].Recipient != "alice" {
		t.Fatalf("new row recipient = %q, want alice", msgs[1].Recipient)
	}
}
