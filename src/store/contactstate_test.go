package store_test

import (
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/store"

	_ "modernc.org/sqlite"
)

func openStateStore(t *testing.T) *store.Store {
	t.Helper()
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { messageStore.Close() })
	return messageStore
}

func TestContactWriteRejectsInvalidStateNonceCouples(t *testing.T) {
	messageStore := openStateStore(t)
	invalid := []store.Contact{
		{ID: "11111111111111111111111111111111", Pubkey: "cHVi", State: "bogus"},
		{ID: "22222222222222222222222222222222", Pubkey: "cHVi", State: store.ContactStateAccepted, OfferNonce: "ab12"},
		{ID: "33333333333333333333333333333333", Pubkey: "cHVi", State: store.ContactStateCandidate, OfferNonce: "ab12"},
		{ID: "44444444444444444444444444444444", Pubkey: "cHVi", State: store.ContactStateOutgoing},
		{ID: "55555555555555555555555555555555", Pubkey: "cHVi", State: store.ContactStateOutgoing, OfferNonce: "zz"},
		{ID: "66666666666666666666666666666666", Pubkey: "cHVi", State: store.ContactStateIncoming, OfferNonce: "zz"},
	}
	for _, tc := range invalid {
		if _, err := messageStore.UpsertContact(tc); err == nil {
			t.Fatalf("UpsertContact(%+v) must fail (invalid state/nonce couple)", tc)
		}
		if _, err := messageStore.UpdateContact(tc); err == nil {
			t.Fatalf("UpdateContact(%+v) must fail (invalid state/nonce couple)", tc)
		}
	}
}

func TestContactWriteAcceptsLegalStateNonceCouples(t *testing.T) {
	messageStore := openStateStore(t)
	valid := []store.Contact{
		{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Pubkey: "cHVi", State: store.ContactStateCandidate},
		{ID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Pubkey: "cHVi", State: store.ContactStateOutgoing, OfferNonce: "ab12"},
		{ID: "cccccccccccccccccccccccccccccccc", Pubkey: "cHVi", State: store.ContactStateIncoming},
		{ID: "dddddddddddddddddddddddddddddddd", Pubkey: "cHVi", State: store.ContactStateIncoming, OfferNonce: "ab12"},
		{ID: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", Pubkey: "cHVi", State: store.ContactStateAccepted},
	}
	for _, tc := range valid {
		if _, err := messageStore.UpsertContact(tc); err != nil {
			t.Fatalf("UpsertContact(%+v) must succeed: %v", tc, err)
		}
	}
}

func TestContactWriteRejectsIDPubkeyMismatch(t *testing.T) {
	messageStore := openStateStore(t)
	rawPubkey := make([]byte, ed25519.PublicKeySize)
	for i := range rawPubkey {
		rawPubkey[i] = byte(i + 1)
	}
	pubkeyText := base64.StdEncoding.EncodeToString(rawPubkey)
	publicKey := ed25519.PublicKey(rawPubkey)
	mismatched := store.Contact{
		ID:     strings.Repeat("00", 16),
		Pubkey: pubkeyText, State: store.ContactStateCandidate,
	}
	if _, err := messageStore.UpsertContact(mismatched); err == nil {
		t.Fatal("UpsertContact with ID not matching pubkey fingerprint must fail")
	}
	matched := mismatched
	matched.ID = identity.FingerprintOf(publicKey).Hex()
	if _, err := messageStore.UpsertContact(matched); err != nil {
		t.Fatalf("UpsertContact with matching ID/pubkey must succeed: %v", err)
	}
}

func TestGetContactRejectsBogusStateRow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	messageStore, err := store.Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	messageStore.Close()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO contact (id, pubkey, state) VALUES (?, ?, 'bogus')`,
		"ffffffffffffffffffffffffffffffff", "cHVi"); err != nil {
		t.Fatalf("insert bogus row: %v", err)
	}
	db.Close()

	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()
	if _, _, err := reopened.GetContact("ffffffffffffffffffffffffffffffff"); err == nil {
		t.Fatal("GetContact on bogus-state row must fail")
	}
}
