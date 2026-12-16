package store

import (
	"path/filepath"
	"testing"
)

func TestIdentityRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.db")

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	row := IdentityRow{
		Version:    1,
		Pubkey:     []byte("pubkey-123456789012345678901234"),
		Salt:       []byte("salt123456789012"),
		Nonce:      []byte("nonce1234567"),
		Ciphertext: []byte("ciphertext-12345678901234567890123456789012"),
		Iterations: 600000,
	}

	if err := st.UpsertIdentityRow(row); err != nil {
		t.Fatalf("UpsertIdentityRow: %v", err)
	}

	got, found, err := st.GetIdentityRow()
	if err != nil {
		t.Fatalf("GetIdentityRow: %v", err)
	}
	if !found {
		t.Fatal("GetIdentityRow should find the row")
	}
	if got.Version != row.Version {
		t.Fatalf("Version mismatch: got %d want %d", got.Version, row.Version)
	}
	if !bytesEqual(got.Pubkey, row.Pubkey) {
		t.Fatalf("Pubkey mismatch: got %x want %x", got.Pubkey, row.Pubkey)
	}
	if !bytesEqual(got.Salt, row.Salt) {
		t.Fatalf("Salt mismatch: got %x want %x", got.Salt, row.Salt)
	}
	if !bytesEqual(got.Nonce, row.Nonce) {
		t.Fatalf("Nonce mismatch: got %x want %x", got.Nonce, row.Nonce)
	}
	if !bytesEqual(got.Ciphertext, row.Ciphertext) {
		t.Fatalf("Ciphertext mismatch: got %x want %x", got.Ciphertext, row.Ciphertext)
	}
	if got.Iterations != row.Iterations {
		t.Fatalf("Iterations mismatch: got %d want %d", got.Iterations, row.Iterations)
	}
}

func TestIdentityEmptyDB(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "empty.db")

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	_, found, err := st.GetIdentityRow()
	if err != nil {
		t.Fatalf("GetIdentityRow: %v", err)
	}
	if found {
		t.Fatal("GetIdentityRow should not find row in empty DB")
	}
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
