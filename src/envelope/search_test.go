package envelope

import (
	"strings"
	"testing"
)

func TestSearchPeerRoundTrip(t *testing.T) {
	var fingerprint [16]byte
	copy(fingerprint[:], "0123456789abcdef")
	payload := EncodeSearchPeer(fingerprint)
	got, err := DecodeSearchPeer(payload)
	if err != nil {
		t.Fatalf("DecodeSearchPeer: %v", err)
	}
	if got != fingerprint {
		t.Fatalf("fingerprint = %x, want %x", got, fingerprint)
	}
	if _, err := DecodeSearchPeer(payload[:15]); err == nil {
		t.Fatal("short SEARCH_PEER payload must fail")
	}
	if _, err := DecodeSearchPeer(append(payload, 'x')); err == nil {
		t.Fatal("oversized SEARCH_PEER payload must fail")
	}
}

func TestSearchPeerAckRoundTrip(t *testing.T) {
	var fingerprint [16]byte
	copy(fingerprint[:], "fedcba9876543210")
	payload, err := EncodeSearchPeerAck(fingerprint, "203.0.113.9:54321")
	if err != nil {
		t.Fatalf("EncodeSearchPeerAck: %v", err)
	}
	gotFingerprint, endpoint, err := DecodeSearchPeerAck(payload)
	if err != nil {
		t.Fatalf("DecodeSearchPeerAck: %v", err)
	}
	if gotFingerprint != fingerprint || endpoint != "203.0.113.9:54321" {
		t.Fatalf("decoded = %x %q", gotFingerprint, endpoint)
	}

	unknown, err := EncodeSearchPeerAck(fingerprint, "")
	if err != nil {
		t.Fatalf("EncodeSearchPeerAck unknown: %v", err)
	}
	if _, endpoint, err := DecodeSearchPeerAck(unknown); err != nil || endpoint != "" {
		t.Fatalf("unknown endpoint = %q err=%v, want empty", endpoint, err)
	}

	if _, err := EncodeSearchPeerAck(fingerprint,
		strings.Repeat("a", MaxObservedSize+1)); err == nil {
		t.Fatal("endpoint above MaxObservedSize must not encode")
	}
	oversized := append(append([]byte{}, unknown...),
		strings.Repeat("a", MaxObservedSize+1)...)
	if _, endpoint, err := DecodeSearchPeerAck(oversized); err != nil || endpoint != "" {
		t.Fatalf("oversized suffix = %q err=%v, want ignored", endpoint, err)
	}
}

func TestSearchPeerTypeNames(t *testing.T) {
	if SEARCH_PEER.String() != "SEARCH_PEER" ||
		SEARCH_PEER_ACK.String() != "SEARCH_PEER_ACK" {
		t.Fatalf("type names = %q/%q", SEARCH_PEER.String(), SEARCH_PEER_ACK.String())
	}
}
