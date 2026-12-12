package envelope

import (
	"bytes"
	"crypto/ed25519"
	"strings"
	"testing"
)

func TestContactOfferPayloadRoundTrip(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	offerNonce := bytes.Repeat([]byte{7}, OfferNonceSize)
	payload, err := EncodeContactOffer(offerNonce, publicKey, "alice")
	if err != nil {
		t.Fatal(err)
	}
	gotNonce, gotKey, gotName, err := DecodeContactOffer(payload)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotNonce, offerNonce) || !bytes.Equal(gotKey, publicKey) || gotName != "alice" {
		t.Fatalf("offer = %x %x %q", gotNonce, gotKey, gotName)
	}
	ackPayload, err := EncodeContactOfferAck(offerNonce, publicKey)
	if err != nil {
		t.Fatal(err)
	}
	gotNonce, gotKey, err = DecodeContactOfferAck(ackPayload)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotNonce, offerNonce) || !bytes.Equal(gotKey, publicKey) {
		t.Fatalf("ack = %x %x", gotNonce, gotKey)
	}
}

func TestContactOfferPayloadRejectsBadInput(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	offerNonce := bytes.Repeat([]byte{7}, OfferNonceSize)
	if _, err := EncodeContactOffer(offerNonce[:8], publicKey, "alice"); err == nil {
		t.Fatal("short nonce: want error")
	}
	if _, err := EncodeContactOffer(offerNonce, publicKey[:16], "alice"); err == nil {
		t.Fatal("short pubkey: want error")
	}
	longName := strings.Repeat("a", MaxNameSize+1)
	if _, err := EncodeContactOffer(offerNonce, publicKey, longName); err == nil {
		t.Fatal("long name: want error")
	}
	if _, _, _, err := DecodeContactOffer([]byte{1, 2, 3}); err == nil {
		t.Fatal("short offer payload: want error")
	}
	if _, _, err := DecodeContactOfferAck([]byte{1, 2, 3}); err == nil {
		t.Fatal("short ack payload: want error")
	}
}
