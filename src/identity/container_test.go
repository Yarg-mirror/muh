package identity

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptedSeedFileRoundTrip(t *testing.T) {
	seed := make([]byte, 32)
	for idx := range seed {
		seed[idx] = byte(idx)
	}
	enc, err := EncryptSeed(seed, []byte("passphrase"), PasswordIterations)
	if err != nil {
		t.Fatalf("EncryptSeed: %v", err)
	}
	path := filepath.Join(t.TempDir(), "seed.bin")
	if err := SaveEncryptedSeedFile(path, enc); err != nil {
		t.Fatalf("SaveEncryptedSeedFile: %v", err)
	}
	got, err := LoadEncryptedSeedFile(path)
	if err != nil {
		t.Fatalf("LoadEncryptedSeedFile: %v", err)
	}
	if got.Version != enc.Version || got.Iterations != enc.Iterations ||
		!bytes.Equal(got.Salt, enc.Salt) || !bytes.Equal(got.Nonce, enc.Nonce) ||
		!bytes.Equal(got.Ciphertext, enc.Ciphertext) {
		t.Fatalf("round-trip mismatch: got %+v want %+v", got, enc)
	}
	plain, err := DecryptSeed(got, []byte("passphrase"))
	if err != nil {
		t.Fatalf("DecryptSeed: %v", err)
	}
	if !bytes.Equal(plain, seed) {
		t.Fatal("decrypted seed mismatch")
	}
}

func TestEncryptedSeedFilePermissions0600(t *testing.T) {
	enc, err := EncryptSeed(make([]byte, 32), nil, 0)
	if err != nil {
		t.Fatalf("EncryptSeed: %v", err)
	}
	path := filepath.Join(t.TempDir(), "seed.bin")
	if err := SaveEncryptedSeedFile(path, enc); err != nil {
		t.Fatalf("SaveEncryptedSeedFile: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permissions = %o, want 600", perm)
	}
}

func TestLoadEncryptedSeedFileMissing(t *testing.T) {
	if _, err := LoadEncryptedSeedFile(filepath.Join(t.TempDir(), "absent.bin")); err == nil {
		t.Fatal("LoadEncryptedSeedFile accepted a missing file")
	}
}

func TestLoadEncryptedSeedFileTruncated(t *testing.T) {
	enc, err := EncryptSeed(make([]byte, 32), []byte("p"), PasswordIterations)
	if err != nil {
		t.Fatalf("EncryptSeed: %v", err)
	}
	raw, err := encodeEncryptedSeedFile(enc)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if _, err := decodeEncryptedSeedFile(raw[:len(raw)-3]); err == nil {
		t.Fatal("truncated file accepted")
	}
	if _, err := decodeEncryptedSeedFile(append(raw, 0)); err == nil {
		t.Fatal("trailing bytes accepted")
	}
}

func TestFromSeedAndSeedBytesRoundTrip(t *testing.T) {
	id, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	seed := id.SeedBytes()
	clone := append([]byte(nil), seed...)
	if len(seed) != 32 {
		t.Fatalf("seed length = %d, want 32", len(seed))
	}
	again, err := FromSeed(seed)
	if err != nil {
		t.Fatalf("FromSeed: %v", err)
	}
	if !bytes.Equal(again.PublicKey(), id.PublicKey()) {
		t.Fatal("FromSeed(SeedBytes()) does not reproduce the public key")
	}
	// SeedBytes must return a copy, never the internal slice.
	seed[0] ^= 0xFF
	if !bytes.Equal(clone, id.SeedBytes()) {
		t.Fatal("SeedBytes exposed the internal slice")
	}
}
