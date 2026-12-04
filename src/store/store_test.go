package store_test

import (
	"path/filepath"
	"testing"

	"github.com/kane/uchat/src/store"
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
	if err := st.Record("alice", "hello"); err != nil {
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
	if msgs[0].Sender != "alice" || msgs[0].Message != "hello" {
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
		if err := st.Record("alice", "message"); err != nil {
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
