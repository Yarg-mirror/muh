package store_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/store"

	_ "modernc.org/sqlite"
)

func TestMessageStatusValidValues(t *testing.T) {
	for _, status := range []store.MessageStatus{
		store.StatusPending, store.StatusDelivered,
		store.StatusFailed, store.StatusQuarantined,
	} {
		if !status.Valid() {
			t.Fatalf("Status %q must be valid", status)
		}
	}
	for _, status := range []store.MessageStatus{"", "bogus", "DELIVERED"} {
		if status.Valid() {
			t.Fatalf("Status %q must be invalid", status)
		}
	}
}

// tranche2MessageSchema is the message table as written by the
// tranche-1/2 code: boolean flags plus the dual-written status
// column with the old precedence (failed wins over limbo).
const tranche2MessageSchema = `CREATE TABLE message (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	received_at TEXT NOT NULL,
	sent_at TEXT NOT NULL DEFAULT '',
	sender TEXT NOT NULL,
	recipient TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL,
	raw_envelope BLOB,
	checksum TEXT NOT NULL DEFAULT '',
	delivered INTEGER NOT NULL DEFAULT 0,
	failed INTEGER NOT NULL DEFAULT 0,
	limbo INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'pending'
		CHECK(status IN ('pending', 'delivered', 'failed', 'quarantined'))
)`

type boolCombo struct {
	name      string
	delivered int
	failed    int
	limbo     int
	want      string
}

// oldStatus is the tranche-2 mapping (failed dominates), used to
// seed the fixture rows as the previous code wrote them.
func (combo boolCombo) oldStatus() string {
	switch {
	case combo.failed == 1:
		return "failed"
	case combo.limbo == 1:
		return "quarantined"
	case combo.delivered == 1:
		return "delivered"
	default:
		return "pending"
	}
}

// want is the tranche-3 mapping: quarantined dominates, so every
// limbo row stays quarantined regardless of the other flags.
var allCombos = []boolCombo{
	{name: "c000", want: "pending"},
	{name: "c100", delivered: 1, want: "delivered"},
	{name: "c010", failed: 1, want: "failed"},
	{name: "c001", limbo: 1, want: "quarantined"},
	{name: "c110", delivered: 1, failed: 1, want: "failed"},
	{name: "c101", delivered: 1, limbo: 1, want: "quarantined"},
	{name: "c011", failed: 1, limbo: 1, want: "quarantined"},
	{name: "c111", delivered: 1, failed: 1, limbo: 1, want: "quarantined"},
}

func queryStatuses(t *testing.T, path string) map[string]string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT message, status FROM message ORDER BY id ASC")
	if err != nil {
		t.Fatalf("query statuses: %v", err)
	}
	defer rows.Close()
	statuses := make(map[string]string)
	for rows.Next() {
		var text, status string
		if err := rows.Scan(&text, &status); err != nil {
			t.Fatalf("scan status: %v", err)
		}
		statuses[text] = status
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return statuses
}

func TestTranche2DBMigratesToStatusOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tranche2.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture db: %v", err)
	}
	if _, err := db.Exec(tranche2MessageSchema); err != nil {
		t.Fatalf("create tranche2 schema: %v", err)
	}
	for i, combo := range allCombos {
		receivedAt := "2026-01-01T00:00:0" + string(rune('0'+i)) + "Z"
		if _, err := db.Exec(`INSERT INTO message
			(received_at, sender, recipient, message, checksum, delivered, failed, limbo, status)
			VALUES (?, 'alice', 'bob', ?, ?, ?, ?, ?, ?)`,
			receivedAt, combo.name, "sum-"+combo.name,
			combo.delivered, combo.failed, combo.limbo, combo.oldStatus()); err != nil {
			t.Fatalf("insert %s: %v", combo.name, err)
		}
	}
	if _, err := db.Exec(`INSERT INTO message
		(received_at, sender, recipient, message, checksum, delivered, failed, limbo, status)
		VALUES ('2026-01-01T00:00:09Z', 'alice', 'bob', 'c000-empty', '', 0, 0, 0, 'pending')`); err != nil {
		t.Fatalf("insert empty-checksum row: %v", err)
	}
	db.Close()

	messageStore, err := store.Open(path)
	if err != nil {
		t.Fatalf("open migrated store: %v", err)
	}
	defer messageStore.Close()
	assignIDs(t, path)

	statuses := queryStatuses(t, path)
	for _, combo := range allCombos {
		if statuses[combo.name] != combo.want {
			t.Fatalf("status[%s] = %q, want %q (all: %v)", combo.name, statuses[combo.name], combo.want, statuses)
		}
	}
	if statuses["c000-empty"] != "pending" {
		t.Fatalf("status[c000-empty] = %q, want pending", statuses["c000-empty"])
	}
	assertBoolColumnsDropped(t, path)
	assertMigratedVisibility(t, messageStore)
}

func assertBoolColumnsDropped(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query("PRAGMA table_info(message)")
	if err != nil {
		t.Fatalf("table_info: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid, notNull, pk int
			name, colType    string
			defaultValue     sql.NullString
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultValue, &pk); err != nil {
			t.Fatalf("scan table_info: %v", err)
		}
		if name == "delivered" || name == "failed" || name == "limbo" {
			t.Fatalf("bool column %q must be dropped by migration", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
}

func assignIDs(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db for ids: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE message SET sender_id='mefp', recipient_id='peerfp'"); err != nil {
		t.Fatalf("assign ids: %v", err)
	}
}

func assertMigratedVisibility(t *testing.T, messageStore *store.Store) {
	t.Helper()
	visible, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(visible) != 5 {
		t.Fatalf("visible messages = %d, want 5 (non-quarantined rows incl. empty-checksum)", len(visible))
	}
	for _, msg := range visible {
		want := statusesByName()[msg.Message]
		if string(msg.Status) != want {
			t.Fatalf("scanned Status(%s) = %q, want column %q", msg.Message, msg.Status, want)
		}
	}
	pending, err := messageStore.Pending("peerfp")
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || pending[0].Message != "c000" {
		t.Fatalf("pending = %+v, want only c000 (empty-checksum row excluded)", pending)
	}
	limbo, err := messageStore.MessagesLimboBySender("mefp")
	if err != nil {
		t.Fatalf("limbo: %v", err)
	}
	if len(limbo) != 4 {
		t.Fatalf("limbo = %d, want 4 (all quarantined combos)", len(limbo))
	}
}

func statusesByName() map[string]string {
	out := map[string]string{"c000-empty": "pending"}
	for _, combo := range allCombos {
		out[combo.name] = combo.want
	}
	return out
}

func TestStatusColumnTracksWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dual.db")
	messageStore, err := store.Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()

	var alphaID, bravoID [16]byte
	copy(alphaID[:], []byte("alpha-id-012345"))
	copy(bravoID[:], []byte("bravo-id-012345"))
	mkRaw := func(text string, seq uint64, senderID, recipientID [16]byte) ([]byte, string) {
		env := envelope.New(envelope.MSG)
		env.Payload = []byte(text)
		env.Seq = seq
		env.SenderID = senderID
		env.RecipientID = recipientID
		raw, err := env.MarshalBinary()
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return raw, env.Checksum
	}
	statusOf := func(text string) string {
		return queryStatuses(t, path)[text]
	}

	raw, sum := mkRaw("out-one", 1, alphaID, bravoID)
	if _, _, err := messageStore.Record("alice", "bob", "out-one", sum, "", raw); err != nil {
		t.Fatalf("record outgoing: %v", err)
	}
	if got := statusOf("out-one"); got != "pending" {
		t.Fatalf("status after record = %q, want pending", got)
	}
	if err := messageStore.Deliver(sum); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if got := statusOf("out-one"); got != "delivered" {
		t.Fatalf("status after deliver = %q, want delivered", got)
	}

	raw, sum = mkRaw("out-two", 2, alphaID, bravoID)
	if _, _, err := messageStore.Record("alice", "bob", "out-two", sum, "", raw); err != nil {
		t.Fatalf("record outgoing 2: %v", err)
	}
	if _, err := messageStore.Fail(sum); err != nil {
		t.Fatalf("fail: %v", err)
	}
	if got := statusOf("out-two"); got != "failed" {
		t.Fatalf("status after fail = %q, want failed", got)
	}

	raw, sum = mkRaw("in-limbo", 1, bravoID, alphaID)
	if _, _, err := messageStore.RecordIncoming(store.IncomingMessage{
		SenderID: "bravohex", RecipientID: "alphahex", Sender: "bob", Recipient: "alice",
		Message: "in-limbo", Checksum: sum, RawEnvelope: raw, Limbo: true,
	}); err != nil {
		t.Fatalf("record incoming limbo: %v", err)
	}
	if got := statusOf("in-limbo"); got != "quarantined" {
		t.Fatalf("status after limbo record = %q, want quarantined", got)
	}
	if err := messageStore.Deliver(sum); err != nil {
		t.Fatalf("deliver limbo row: %v", err)
	}
	if got := statusOf("in-limbo"); got != "quarantined" {
		t.Fatalf("status after deliver on limbo row = %q, want quarantined (ack does not reveal)", got)
	}
	if err := messageStore.RevealLimbo("bravohex"); err != nil {
		t.Fatalf("reveal limbo: %v", err)
	}
	if got := statusOf("in-limbo"); got != "delivered" {
		t.Fatalf("status after reveal = %q, want delivered", got)
	}
}
