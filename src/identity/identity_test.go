package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateProducesVerifiableIdentity(t *testing.T) {
	id, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(id.PublicKey()) != ed25519.PublicKeySize {
		t.Fatalf("public key size = %d, want %d", len(id.PublicKey()), ed25519.PublicKeySize)
	}
	sig := id.Sign([]byte("hello"))
	if len(sig) != ed25519.SignatureSize {
		t.Fatalf("signature size = %d, want %d", len(sig), ed25519.SignatureSize)
	}
	if !Verify(id.PublicKey(), []byte("hello"), sig) {
		t.Fatal("Verify rejected a valid signature")
	}
}

func TestVerifyRejectsTamperedMessageAndSignature(t *testing.T) {
	id, err := fromSeed(bytes.Repeat([]byte{1}, ed25519.SeedSize))
	if err != nil {
		t.Fatalf("fromSeed: %v", err)
	}
	sig := id.Sign([]byte("hello"))
	if Verify(id.PublicKey(), []byte("hellp"), sig) {
		t.Fatal("Verify accepted a tampered message")
	}
	tampered := bytes.Clone(sig)
	tampered[0] ^= 1
	if Verify(id.PublicKey(), []byte("hello"), tampered) {
		t.Fatal("Verify accepted a tampered signature")
	}
	other, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if Verify(other.PublicKey(), []byte("hello"), sig) {
		t.Fatal("Verify accepted a signature from another key")
	}
	if Verify(ed25519.PublicKey{}, []byte("hello"), sig) {
		t.Fatal("Verify accepted an empty public key")
	}
}

func TestIDIsTruncatedSHA256OfPublicKey(t *testing.T) {
	pub := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize)).Public().(ed25519.PublicKey)
	id, err := fromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	if err != nil {
		t.Fatalf("fromSeed: %v", err)
	}
	if !bytes.Equal(id.PublicKey(), pub) {
		t.Fatalf("public key = %x, want %x", id.PublicKey(), pub)
	}
	sum := sha256.Sum256(pub)
	if id.ID() != [16]byte(sum[:16]) {
		t.Fatalf("ID = %x, want %x", id.ID(), sum[:16])
	}
}

func TestSaveLoadRoundTripWithStrictPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.key")
	id, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := Save(id, path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat saved key: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key file perm = %o, want 600", info.Mode().Perm())
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !bytes.Equal(loaded.PublicKey(), id.PublicKey()) || loaded.ID() != id.ID() {
		t.Fatal("loaded identity differs from saved identity")
	}
	if id := loaded; !Verify(id.PublicKey(), []byte("hello"), id.Sign([]byte("hello"))) {
		t.Fatal("loaded identity cannot sign and verify")
	}
}

func TestLoadOrCreateReusesExistingKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.key")
	first, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("LoadOrCreate (create): %v", err)
	}
	second, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("LoadOrCreate (load): %v", err)
	}
	if first.ID() != second.ID() {
		t.Fatal("LoadOrCreate regenerated an existing key")
	}
}

func TestLoadRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.key")
	if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
		t.Fatalf("write corrupt key: %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load accepted a corrupt key file")
	}
	if _, err := LoadOrCreate(path); err == nil {
		t.Fatal("LoadOrCreate silently regenerated over a corrupt key file")
	}
}

func TestSaveRejectsNilIdentity(t *testing.T) {
	if err := Save(nil, filepath.Join(t.TempDir(), "node.key")); err == nil {
		t.Fatal("Save accepted a nil identity")
	}
}
