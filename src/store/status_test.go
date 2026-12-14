package store_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/store"

	_ "modernc.org/sqlite"
)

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
		return raw, env.Checksum.Hex()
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
