package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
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

func readBase64File(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("decode %s as base64: %v (content %q)", path, err, raw)
	}
	return decoded
}

func TestSaveLoadRoundTripBase64Pair(t *testing.T) {
	base := filepath.Join(t.TempDir(), "node")
	id, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := Save(id, base); err != nil {
		t.Fatalf("Save: %v", err)
	}
	keyInfo, err := os.Stat(base + ".key")
	if err != nil {
		t.Fatalf("stat .key: %v", err)
	}
	if keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf(".key perm = %o, want 600", keyInfo.Mode().Perm())
	}
	pubInfo, err := os.Stat(base + ".pub")
	if err != nil {
		t.Fatalf("stat .pub: %v", err)
	}
	if pubInfo.Mode().Perm() != 0o644 {
		t.Fatalf(".pub perm = %o, want 644", pubInfo.Mode().Perm())
	}
	if seed := readBase64File(t, base+".key"); len(seed) != ed25519.SeedSize {
		t.Fatalf("decoded .key seed len = %d, want %d", len(seed), ed25519.SeedSize)
	}
	if pub := readBase64File(t, base+".pub"); !bytes.Equal(pub, id.PublicKey()) {
		t.Fatalf("decoded .pub = %x, want %x", pub, id.PublicKey())
	}
	loaded, err := Load(base)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !bytes.Equal(loaded.PublicKey(), id.PublicKey()) || loaded.ID() != id.ID() {
		t.Fatal("loaded identity differs from saved identity")
	}
	if !Verify(loaded.PublicKey(), []byte("hello"), loaded.Sign([]byte("hello"))) {
		t.Fatal("loaded identity cannot sign and verify")
	}
}

func TestLoadOrCreateReusesExistingKey(t *testing.T) {
	base := filepath.Join(t.TempDir(), "node")
	first, err := LoadOrCreate(base)
	if err != nil {
		t.Fatalf("LoadOrCreate (create): %v", err)
	}
	second, err := LoadOrCreate(base)
	if err != nil {
		t.Fatalf("LoadOrCreate (load): %v", err)
	}
	if first.ID() != second.ID() {
		t.Fatal("LoadOrCreate regenerated an existing key")
	}
}

func TestLoadRejectsCorruptKeyFile(t *testing.T) {
	base := filepath.Join(t.TempDir(), "node")
	if err := os.WriteFile(base+".key", []byte("!!not-base64!!"), 0o600); err != nil {
		t.Fatalf("write corrupt .key: %v", err)
	}
	if _, err := Load(base); err == nil {
		t.Fatal("Load accepted a corrupt .key file")
	}
	if _, err := LoadOrCreate(base); err == nil {
		t.Fatal("LoadOrCreate silently regenerated over a corrupt .key file")
	}
}

func TestLoadRejectsMismatchedPubFile(t *testing.T) {
	base := filepath.Join(t.TempDir(), "node")
	id, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := Save(id, base); err != nil {
		t.Fatalf("Save: %v", err)
	}
	other, err := Generate()
	if err != nil {
		t.Fatalf("Generate other: %v", err)
	}
	fakePub := base64.StdEncoding.EncodeToString(other.PublicKey()) + "\n"
	if err := os.WriteFile(base+".pub", []byte(fakePub), 0o644); err != nil {
		t.Fatalf("write mismatched .pub: %v", err)
	}
	if _, err := Load(base); err == nil {
		t.Fatal("Load accepted a .pub that does not match .key")
	}
	if _, err := LoadOrCreate(base); err == nil {
		t.Fatal("LoadOrCreate silently regenerated over a mismatched pair")
	}
}

func TestLoadRejectsMissingPubFile(t *testing.T) {
	base := filepath.Join(t.TempDir(), "node")
	id, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := Save(id, base); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := os.Remove(base + ".pub"); err != nil {
		t.Fatalf("remove .pub: %v", err)
	}
	if _, err := Load(base); err == nil {
		t.Fatal("Load accepted a .key without its .pub")
	}
	if _, err := LoadOrCreate(base); err == nil {
		t.Fatal("LoadOrCreate silently regenerated over a half pair")
	}
}

func TestSaveRejectsNilIdentity(t *testing.T) {
	if err := Save(nil, filepath.Join(t.TempDir(), "node")); err == nil {
		t.Fatal("Save accepted a nil identity")
	}
}
