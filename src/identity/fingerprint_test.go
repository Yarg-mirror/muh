package identity

import (
	"testing"
)

func TestFingerprintParseHexAndZero(t *testing.T) {
	id, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var fingerprint Fingerprint = id.ID()
	if fingerprint.IsZero() {
		t.Fatal("generated identity fingerprint must be non-zero")
	}
	parsed, err := ParseFingerprintHex(fingerprint.Hex())
	if err != nil || parsed != fingerprint {
		t.Fatalf("ParseFingerprintHex(Hex()) = %v,%v, want %v", parsed, err, fingerprint)
	}
	if FingerprintOf(id.PublicKey()) != fingerprint {
		t.Fatal("FingerprintOf(PublicKey()) must equal ID()")
	}
	var zero Fingerprint
	if !zero.IsZero() {
		t.Fatal("zero Fingerprint must report IsZero")
	}
	for _, bad := range []string{"", "zz", "ab12", "000102030405060708090a0b0c0d0e"} {
		if _, err := ParseFingerprintHex(bad); err == nil {
			t.Fatalf("ParseFingerprintHex(%q) must fail", bad)
		}
	}
}
