package messaging

import (
	"testing"

	"github.com/Yarg-mirror/muh/src/store"
)

func TestOfferNonceParsing(t *testing.T) {
	full := OfferNonce{}
	copy(full[:], []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15})
	if got := full.Hex(); got != "000102030405060708090a0b0c0d0e0f" {
		t.Fatalf("Hex() = %q", got)
	}
	parsed, ok := contactOfferNonce(store.Contact{OfferNonce: full.Hex()})
	if !ok || parsed != full {
		t.Fatalf("contactOfferNonce(valid) = %v,%v, want %v,true", parsed, ok, full)
	}
	for _, bad := range []string{"", "zz", "ab12", "00010203"} {
		if _, ok := contactOfferNonce(store.Contact{OfferNonce: bad}); ok {
			t.Fatalf("contactOfferNonce(%q) must not parse", bad)
		}
	}
	if _, ok := offerNonceFromBytes([]byte{1, 2, 3}); ok {
		t.Fatal("offerNonceFromBytes(short) must not parse")
	}
	if _, ok := offerNonceFromBytes(full[:]); !ok {
		t.Fatal("offerNonceFromBytes(full) must parse")
	}
}
