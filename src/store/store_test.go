package store_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/kane/uchat/src/store"

	_ "modernc.org/sqlite"
)

func TestStoreOpenAndClose(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")

	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	// Verify store is not nil
	if messageStore == nil {
		t.Fatalf("store is nil")
	}

	// Close
	if err := messageStore.Close(); err != nil {
		t.Fatalf("failed to close store: %v", err)
	}
}

func TestStoreRecordAndMessages(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")

	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	const sentAt = "2026-01-02T03:04:05Z"
	raw := []byte(`{"type":"MSG","payload":"hello"}`)
	if _, _, err := messageStore.Record("alice", "bob", "hello", "abc123", sentAt, raw); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	// Read messages
	msgs, err := messageStore.Messages(0, 0)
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
	if msgs[0].ReceivedAt == "" || msgs[0].SentAt != sentAt {
		t.Fatalf("unexpected timestamps: %+v", msgs[0])
	}
	if string(msgs[0].RawEnvelope) != string(raw) {
		t.Fatalf("raw envelope = %q, want %q", msgs[0].RawEnvelope, raw)
	}
}

func TestStoreMessagesDesc(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	for i := range 3 {
		if _, _, err := messageStore.Record("alice", "bob",
			fmt.Sprintf("m%d", i), fmt.Sprintf("checksum-%d", i), "", nil); err != nil {
			t.Fatalf("record message %d: %v", i, err)
		}
	}

	msgs, err := messageStore.MessagesDesc(2, 0)
	if err != nil {
		t.Fatalf("messages desc: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Message != "m2" || msgs[1].Message != "m1" {
		t.Fatalf("desc messages = %+v, want m2, m1", msgs)
	}
}

func TestStoreMessagesOffsetWithoutLimit(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	for i := range 3 {
		if _, _, err := messageStore.Record("alice", "bob",
			fmt.Sprintf("m%d", i), fmt.Sprintf("checksum-%d", i), "", nil); err != nil {
			t.Fatalf("record message %d: %v", i, err)
		}
	}

	msgs, err := messageStore.Messages(0, 1)
	if err != nil {
		t.Fatalf("messages offset: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Message != "m1" || msgs[1].Message != "m2" {
		t.Fatalf("offset messages = %+v, want m1, m2", msgs)
	}

	msgs, err = messageStore.MessagesDesc(0, 1)
	if err != nil {
		t.Fatalf("messages desc offset: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Message != "m1" || msgs[1].Message != "m0" {
		t.Fatalf("desc offset messages = %+v, want m1, m0", msgs)
	}
}

func TestStoreRecordsUniqueChecksums(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")

	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	for i := range 5 {
		checksum := fmt.Sprintf("sum-%d", i)
		if _, _, err := messageStore.Record("alice", "bob", "message", checksum, "", nil); err != nil {
			t.Fatalf("record failed: %v", err)
		}
	}

	msgs, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}

	if len(msgs) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(msgs))
	}
}

func TestStoreDeduplicatesChecksums(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	stored, inserted, err := messageStore.Record("alice", "bob", "duplicate", "same", "", nil)
	if err != nil {
		t.Fatalf("first record failed: %v", err)
	}
	if !inserted || stored.ID == 0 || stored.ReceivedAt == "" {
		t.Fatalf("first record not returned: %+v inserted=%v", stored, inserted)
	}
	if _, inserted, err = messageStore.Record("alice", "bob", "duplicate", "same", "", nil); err != nil {
		t.Fatalf("duplicate record failed: %v", err)
	}
	if inserted {
		t.Fatal("duplicate checksum reported as inserted")
	}
	if _, _, err := messageStore.Record("alice", "bob", "raw one", "", "", nil); err != nil {
		t.Fatalf("empty checksum record failed: %v", err)
	}
	if _, _, err := messageStore.Record("alice", "bob", "raw two", "", "", nil); err != nil {
		t.Fatalf("second empty checksum record failed: %v", err)
	}

	msgs, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected 1 duplicate + 2 empty checksums, got %d", len(msgs))
	}
}

func TestStorePending(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	raw := []byte(`{"type":"MSG"}`)
	if _, _, err := messageStore.Record("alice", "bob", "first", "sum1", "2026-01-01T00:00:00Z", raw); err != nil {
		t.Fatalf("record first failed: %v", err)
	}
	if _, _, err := messageStore.Record("alice", "127.0.0.1:9999", "second", "sum2", "", raw); err != nil {
		t.Fatalf("record second failed: %v", err)
	}
	if _, _, err := messageStore.Record("alice", "bob", "delivered", "sum3", "", raw); err != nil {
		t.Fatalf("record delivered failed: %v", err)
	}
	if err := messageStore.Deliver("sum3"); err != nil {
		t.Fatalf("deliver failed: %v", err)
	}
	if _, _, err := messageStore.Record("alice", "carol", "other", "sum4", "", raw); err != nil {
		t.Fatalf("record other failed: %v", err)
	}
	if _, _, err := messageStore.Record("alice", "bob", "failed", "sum5", "", raw); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	if _, err := messageStore.Fail("sum5"); err != nil {
		t.Fatalf("fail failed: %v", err)
	}

	pending, err := messageStore.Pending("alice", "bob", "127.0.0.1:9999")
	if err != nil {
		t.Fatalf("pending failed: %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("expected 2 pending messages, got %d", len(pending))
	}
	if pending[0].Message != "first" || pending[1].Message != "second" {
		t.Fatalf("unexpected pending messages: %+v", pending)
	}
	if string(pending[0].RawEnvelope) != string(raw) {
		t.Fatalf("raw envelope lost in pending query")
	}
}

func TestStoreDeliverMarksMessage(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	if _, _, err := messageStore.Record("alice", "bob", "hello", "abc123", "", nil); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	msgs, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if msgs[0].Checksum != "abc123" {
		t.Fatalf("expected checksum abc123, got %q", msgs[0].Checksum)
	}
	if msgs[0].Delivered {
		t.Fatalf("message must start with delivered=false")
	}

	if err := messageStore.Deliver("abc123"); err != nil {
		t.Fatalf("deliver failed: %v", err)
	}
	msgs, err = messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if !msgs[0].Delivered {
		t.Fatalf("message must be delivered after Deliver")
	}
}

func TestStoreFailAndDeliver(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	if _, _, err := messageStore.Record("alice", "bob", "hello", "sum", "", nil); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	changed, err := messageStore.Fail("sum")
	if err != nil {
		t.Fatalf("fail failed: %v", err)
	}
	if !changed {
		t.Fatal("Fail must report the changed row")
	}
	msgs, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if !msgs[0].Failed || msgs[0].Delivered {
		t.Fatalf("message must be failed and undelivered: %+v", msgs[0])
	}

	if err := messageStore.Deliver("sum"); err != nil {
		t.Fatalf("deliver failed: %v", err)
	}
	msgs, err = messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if msgs[0].Failed || !msgs[0].Delivered {
		t.Fatalf("delivery must clear failure: %+v", msgs[0])
	}
	changed, err = messageStore.Fail("sum")
	if err != nil {
		t.Fatalf("fail after delivery: %v", err)
	}
	if changed {
		t.Fatal("Fail must not change a delivered message")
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

	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open migrated store: %v", err)
	}
	defer messageStore.Close()

	if _, _, err := messageStore.Record("bob", "alice", "hi", "def456", "2026-01-02T03:04:05Z", nil); err != nil {
		t.Fatalf("record on migrated store: %v", err)
	}
	msgs, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0].ReceivedAt != "2026-01-01T00:00:00Z" {
		t.Fatalf("legacy received_at = %q", msgs[0].ReceivedAt)
	}
	if msgs[0].SentAt != "" || msgs[0].RawEnvelope != nil {
		t.Fatalf("legacy row should have no sent_at/raw envelope: %+v", msgs[0])
	}
	if msgs[0].Delivered || msgs[0].Checksum != "" || msgs[0].Recipient != "" {
		t.Fatalf("legacy row should default to checksum=\"\", recipient=\"\", delivered=false: %+v", msgs[0])
	}
	if msgs[1].Recipient != "alice" {
		t.Fatalf("new row recipient = %q, want alice", msgs[1].Recipient)
	}
}

func TestDeliverFailEmptyChecksumAreNoOps(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer messageStore.Close()
	if _, _, err := messageStore.Record("alice", "bob", "hi", "", "2026-01-02T03:04:05Z", nil); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := messageStore.Deliver(""); err != nil {
		t.Fatalf("deliver empty: %v", err)
	}
	changed, err := messageStore.Fail("")
	if err != nil || changed {
		t.Fatalf("fail empty changed=%v err=%v, want false,nil", changed, err)
	}
	msgs, err := messageStore.Messages(0, 0)
	if err != nil || len(msgs) != 1 || msgs[0].Delivered || msgs[0].Failed {
		t.Fatalf("msgs=%+v err=%v, want 1 undelivered unfailed", msgs, err)
	}
}
