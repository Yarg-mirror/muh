package envelope

import (
	"bytes"
	"crypto/ed25519"
	"testing"
)

func TestUserBindingMessage(t *testing.T) {
	userPub := []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	transportPub := []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	binding := UserBinding{
		UserPub:      ed25519.PublicKey(userPub),
		TransportPub: ed25519.PublicKey(transportPub),
		UserSig:      make([]byte, ed25519.SignatureSize),
	}
	payload, err := EncodeUserBinding(binding)
	if err != nil {
		t.Fatalf("EncodeUserBinding: %v", err)
	}
	if len(payload) != 128 { // 32+32+64
		t.Fatalf("payload length = %d, want 128", len(payload))
	}
}

func TestDecodeUserBinding(t *testing.T) {
	userPub := []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	transportPub := []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	binding := UserBinding{
		UserPub:      ed25519.PublicKey(userPub),
		TransportPub: ed25519.PublicKey(transportPub),
		UserSig:      make([]byte, ed25519.SignatureSize),
	}
	payload, err := EncodeUserBinding(binding)
	if err != nil {
		t.Fatalf("EncodeUserBinding: %v", err)
	}
	decoded, err := DecodeUserBinding(payload)
	if err != nil {
		t.Fatalf("DecodeUserBinding: %v", err)
	}
	if !bytes.Equal(decoded.UserPub, binding.UserPub) {
		t.Fatalf("decoded userpub mismatch")
	}
	if !bytes.Equal(decoded.TransportPub, binding.TransportPub) {
		t.Fatalf("decoded transportpub mismatch")
	}
	if !bytes.Equal(decoded.UserSig, binding.UserSig) {
		t.Fatalf("decoded usersig mismatch")
	}
}

func TestUserBindingRoundTrip(t *testing.T) {
	userPub := []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	transportPub := []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	_, privateKey, _ := ed25519.GenerateKey(nil)
	binding := UserBinding{
		UserPub:      ed25519.PublicKey(userPub),
		TransportPub: ed25519.PublicKey(transportPub),
		UserSig:      ed25519.Sign(privateKey, UserBindingMessage(userPub, transportPub)),
	}
	payload, err := EncodeUserBinding(binding)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := DecodeUserBinding(payload)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !bytes.Equal(decoded.UserPub, binding.UserPub) {
		t.Fatalf("decoded userpub mismatch")
	}
	if !bytes.Equal(decoded.TransportPub, binding.TransportPub) {
		t.Fatalf("decoded transportpub mismatch")
	}
	if !bytes.Equal(decoded.UserSig, binding.UserSig) {
		t.Fatalf("decoded usersig mismatch")
	}
}

func TestPayloadTooShort(t *testing.T) {
	binding := UserBinding{}
	_, err := EncodeUserBinding(binding)
	if err == nil {
		t.Fatal("expected error for insufficient fields")
	}
}

func TestPayloadTooLong(t *testing.T) {
	binding := UserBinding{
		UserPub:      []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"), // 33 bytes
		TransportPub: ed25519.PublicKey([]byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")),
		UserSig:      []byte{},
	}
	_, err := EncodeUserBinding(binding)
	if err == nil {
		t.Fatal("expected error for too long fields")
	}
}
