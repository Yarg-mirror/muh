package store_test

import (
	"database/sql"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/store"

	_ "modernc.org/sqlite"
)

func contactColumns(t *testing.T, dbPath string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query("PRAGMA table_info(contact)")
	if err != nil {
		t.Fatalf("inspect contact table: %v", err)
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var columnIndex, notNull, primaryKey int
		var columnName, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&columnIndex, &columnName, &columnType,
			&notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatalf("scan contact columns: %v", err)
		}
		names = append(names, columnName)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("inspect contact table rows: %v", err)
	}
	return names
}

func assertContactColumns(t *testing.T, dbPath string) {
	t.Helper()
	want := []string{"id", "name", "nickname", "pubkey", "lastseen", "state", "offer_nonce"}
	got := contactColumns(t, dbPath)
	if len(got) != len(want) {
		t.Fatalf("contact columns = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("contact columns = %v, want %v", got, want)
		}
	}
}

func TestStoreCreatesContactTable(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	if err := messageStore.Close(); err != nil {
		t.Fatalf("failed to close store: %v", err)
	}
	assertContactColumns(t, dbPath)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer db.Close()
	const insert = "INSERT INTO contact (id, pubkey) VALUES (?, ?)"
	if _, err := db.Exec(insert, "00112233445566778899aabbccddeeff", "pubkey-hex"); err != nil {
		t.Fatalf("insert minimal contact: %v", err)
	}
	var contactName, contactNickname, contactLastSeen string
	const selectRow = "SELECT name, nickname, lastseen FROM contact WHERE id = ?"
	row := db.QueryRow(selectRow, "00112233445566778899aabbccddeeff")
	if err := row.Scan(&contactName, &contactNickname, &contactLastSeen); err != nil {
		t.Fatalf("select minimal contact: %v", err)
	}
	if contactName != "" || contactNickname != "" || contactLastSeen != "" {
		t.Fatalf("defaults name=%q nickname=%q lastseen=%q, want empty",
			contactName, contactNickname, contactLastSeen)
	}
}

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

	record := func(recipient [16]byte, text string) string {
		t.Helper()
		env := envelope.New(envelope.MSG)
		env.Payload = []byte(text)
		env.RecipientID = recipient
		raw, err := env.MarshalBinary()
		if err != nil {
			t.Fatalf("marshal %s: %v", text, err)
		}
		if _, _, err := messageStore.Record("alice", "bob", text, env.Checksum, "", raw); err != nil {
			t.Fatalf("record %s: %v", text, err)
		}
		return env.Checksum
	}
	var bobFingerprint, carolFingerprint [16]byte
	copy(bobFingerprint[:], "bob-fingerprint0")
	copy(carolFingerprint[:], "carol-prints-001")

	record(bobFingerprint, "first")
	record(bobFingerprint, "second")
	delivered := record(bobFingerprint, "delivered")
	if err := messageStore.Deliver(delivered); err != nil {
		t.Fatalf("deliver failed: %v", err)
	}
	record(carolFingerprint, "other")
	failed := record(bobFingerprint, "failed")
	if _, err := messageStore.Fail(failed); err != nil {
		t.Fatalf("fail failed: %v", err)
	}

	bobText := hex.EncodeToString(bobFingerprint[:])
	pending, err := messageStore.Pending(bobText)
	if err != nil {
		t.Fatalf("pending failed: %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("expected 2 pending messages, got %d", len(pending))
	}
	if pending[0].Message != "first" || pending[1].Message != "second" {
		t.Fatalf("unexpected pending messages: %+v", pending)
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
	if msgs[0].Status == store.StatusDelivered {
		t.Fatalf("message must start pending, got %q", msgs[0].Status)
	}

	if err := messageStore.Deliver("abc123"); err != nil {
		t.Fatalf("deliver failed: %v", err)
	}
	msgs, err = messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if msgs[0].Status != store.StatusDelivered {
		t.Fatalf("message must be delivered after Deliver, got %q", msgs[0].Status)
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
	if msgs[0].Status != store.StatusFailed {
		t.Fatalf("message must be failed: %+v", msgs[0])
	}

	if err := messageStore.Deliver("sum"); err != nil {
		t.Fatalf("deliver failed: %v", err)
	}
	msgs, err = messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages failed: %v", err)
	}
	if msgs[0].Status != store.StatusDelivered {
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
	if msgs[0].Status != store.StatusPending || msgs[0].Checksum != "" || msgs[0].Recipient != "" {
		t.Fatalf("legacy row should default to checksum=\"\", recipient=\"\", pending: %+v", msgs[0])
	}
	if msgs[1].Recipient != "alice" {
		t.Fatalf("new row recipient = %q, want alice", msgs[1].Recipient)
	}
	assertContactColumns(t, dbPath)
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
	if err != nil || len(msgs) != 1 || msgs[0].Status != store.StatusPending {
		t.Fatalf("msgs=%+v err=%v, want 1 pending", msgs, err)
	}
}

func TestStoreConcurrentRecordSameChecksumInsertsOnce(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer messageStore.Close()
	const writers = 8
	var wg sync.WaitGroup
	inserted := make([]bool, writers)
	errs := make([]error, writers)
	for w := range writers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			_, ins, err := messageStore.Record("alice", "bob", "hi", "dup-checksum", "2026-01-02T03:04:05Z", nil)
			inserted[w], errs[w] = ins, err
		}(w)
	}
	wg.Wait()
	total := 0
	for w := range writers {
		if errs[w] != nil {
			t.Fatalf("writer %d err: %v", w, errs[w])
		}
		if inserted[w] {
			total++
		}
	}
	if total != 1 {
		t.Fatalf("inserted count = %d, want exactly 1", total)
	}
	msgs, err := messageStore.Messages(0, 0)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("msgs=%v err=%v, want 1 row", msgs, err)
	}
}

func TestStoreDeliverFailNeverBoth(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer messageStore.Close()
	record := func(checksum string) {
		t.Helper()
		if _, _, err := messageStore.Record("alice", "bob", "hi", checksum, "2026-01-02T03:04:05Z", nil); err != nil {
			t.Fatalf("record %s: %v", checksum, err)
		}
	}
	record("seq-checksum")
	if err := messageStore.Deliver("seq-checksum"); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	changed, err := messageStore.Fail("seq-checksum")
	if err != nil || changed {
		t.Fatalf("fail after deliver changed=%v err=%v, want false,nil (late ACK wins)", changed, err)
	}
	record("race-checksum")
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(2)
		go func() { defer wg.Done(); _ = messageStore.Deliver("race-checksum") }()
		go func() { defer wg.Done(); _, _ = messageStore.Fail("race-checksum") }()
	}
	wg.Wait()
	msgs, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	for _, m := range msgs {
		switch m.Status {
		case store.StatusPending, store.StatusDelivered, store.StatusFailed, store.StatusQuarantined:
		default:
			t.Fatalf("message %s has invalid status %q: %+v", m.Checksum, m.Status, m)
		}
	}
}

func TestStoreMigratesSchemaWithoutTimestampColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "ancient.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if _, err := raw.Exec(`CREATE TABLE message (
		id INTEGER PRIMARY KEY AUTOINCREMENT, sender TEXT NOT NULL, message TEXT NOT NULL)`); err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	raw.Close()
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open migrated: %v", err)
	}
	defer messageStore.Close()
	if _, _, err := messageStore.Record("alice", "bob", "hi", "c1", "2026-01-02T03:04:05Z", nil); err != nil {
		t.Fatalf("record after migration: %v", err)
	}
}

func TestStoreReopenIsIdempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	first, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	if _, _, err := first.Record("alice", "bob", "hi", "c1", "2026-01-02T03:04:05Z", nil); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	second, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer second.Close()
	msgs, err := second.Messages(0, 0)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("after reopen msgs=%v err=%v, want 1 row", msgs, err)
	}
}

func TestStorePaginationEdges(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer messageStore.Close()
	for i := range 3 {
		checksum := fmt.Sprintf("c%d", i)
		if _, _, err := messageStore.Record("alice", "bob", fmt.Sprintf("m%d", i), checksum, "2026-01-02T03:04:05Z", nil); err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
	}
	if msgs, err := messageStore.Messages(-1, 0); err != nil || len(msgs) != 3 {
		t.Fatalf("negative limit msgs=%v err=%v, want all 3", msgs, err)
	}
	if msgs, err := messageStore.Messages(0, 100); err != nil || msgs == nil || len(msgs) != 0 {
		t.Fatalf("offset past end msgs=%#v err=%v, want empty non-nil", msgs, err)
	}
	if msgs, err := messageStore.Messages(2, 2); err != nil || len(msgs) != 1 || msgs[0].Message != "m2" {
		t.Fatalf("limit2 offset2 msgs=%v err=%v, want [m2]", msgs, err)
	}
	if msgs, err := messageStore.MessagesDesc(1, 0); err != nil || len(msgs) != 1 || msgs[0].Message != "m2" {
		t.Fatalf("desc first msgs=%v err=%v, want [m2]", msgs, err)
	}
}

func TestStoreSameReceivedAtOrdersByID(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := messageStore.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	for _, msg := range []string{"first", "second"} {
		if _, err := raw.Exec(`INSERT INTO message
			(received_at, sent_at, sender, recipient, message, checksum)
			VALUES ('2026-01-02T03:04:05Z', '', 'alice', 'bob', ?, '')`, msg); err != nil {
			t.Fatalf("insert %s: %v", msg, err)
		}
	}
	raw.Close()
	messageStore, err = store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer messageStore.Close()
	msgs, err := messageStore.Messages(0, 0)
	if err != nil || len(msgs) != 2 || msgs[0].Message != "first" || msgs[1].Message != "second" {
		t.Fatalf("msgs=%v err=%v, want first,second by id", msgs, err)
	}
}
