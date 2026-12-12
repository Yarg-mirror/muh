package store_test

import (
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/store"
)

func TestUpsertContactInsertsAndUpdatesPubkeyPreservingNameLastSeen(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	first := store.Contact{
		ID:       "00112233445566778899aabbccddeeff",
		Name:     "bob",
		Nickname: "bobby",
		Pubkey:   "cHViLWtleS1vbmU=",
		LastSeen: "2026-12-12T10:00:00Z",
	}
	stored, err := messageStore.UpsertContact(first)
	if err != nil {
		t.Fatalf("failed to insert contact: %v", err)
	}
	if stored != first {
		t.Fatalf("inserted contact = %+v, want %+v", stored, first)
	}

	second := store.Contact{
		ID:       first.ID,
		Name:     "robert",
		Nickname: "robertjr",
		Pubkey:   "cHViLWtleS10d28=",
		LastSeen: "2026-12-12T11:00:00Z",
	}
	updated, err := messageStore.UpsertContact(second)
	if err != nil {
		t.Fatalf("failed to update contact: %v", err)
	}
	if updated.Pubkey != second.Pubkey {
		t.Fatalf("updated pubkey = %q, want %q", updated.Pubkey, second.Pubkey)
	}
	if updated.Name != first.Name {
		t.Fatalf("updated name = %q, want preserved %q", updated.Name, first.Name)
	}
	if updated.Nickname != first.Nickname {
		t.Fatalf("updated nickname = %q, want preserved %q", updated.Nickname, first.Nickname)
	}
	if updated.LastSeen != first.LastSeen {
		t.Fatalf("updated lastseen = %q, want preserved %q", updated.LastSeen, first.LastSeen)
	}
}

func TestContactsListsStoredContactsByID(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer messageStore.Close()

	empty, err := messageStore.Contacts()
	if err != nil {
		t.Fatalf("failed to list contacts: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty contacts = %v, want none", empty)
	}

	second := store.Contact{
		ID:       "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Nickname: "bee",
		Pubkey:   "cHViLWtleS1i",
	}
	first := store.Contact{
		ID:       "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Name:     "alice",
		Pubkey:   "cHViLWtleS1h",
		LastSeen: "2026-12-12T10:00:00Z",
	}
	for _, contact := range []store.Contact{second, first} {
		if _, err := messageStore.UpsertContact(contact); err != nil {
			t.Fatalf("failed to upsert contact: %v", err)
		}
	}
	contacts, err := messageStore.Contacts()
	if err != nil {
		t.Fatalf("failed to list contacts: %v", err)
	}
	if len(contacts) != 2 {
		t.Fatalf("contacts = %v, want 2 entries", contacts)
	}
	if contacts[0] != first {
		t.Fatalf("first contact = %+v, want %+v", contacts[0], first)
	}
	if contacts[1] != second {
		t.Fatalf("second contact = %+v, want %+v", contacts[1], second)
	}
}
