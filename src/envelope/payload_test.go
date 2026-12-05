package envelope

import (
	"strings"
	"testing"
	"time"
)

func TestHelloPayloadRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		mode string
		name string
	}{
		{"node", "alice"},
		{"headless", strings.Repeat("a", MaxNameSize)},
		{"node", ""},
	} {
		payload, err := EncodeHello(tc.mode, tc.name)
		if err != nil {
			t.Fatalf("EncodeHello(%q, %q): %v", tc.mode, tc.name, err)
		}
		mode, name, err := DecodeHello(payload)
		if err != nil {
			t.Fatalf("DecodeHello: %v", err)
		}
		if mode != tc.mode || name != tc.name {
			t.Fatalf("round trip = (%q, %q), want (%q, %q)",
				mode, name, tc.mode, tc.name)
		}
	}
}

func TestHelloPayloadErrors(t *testing.T) {
	if _, err := EncodeHello("node", strings.Repeat("a", MaxNameSize+1)); err == nil {
		t.Fatal("name above limit must not encode")
	}
	if _, err := EncodeHello("bogus", "alice"); err == nil {
		t.Fatal("unknown mode must not encode")
	}

	valid, err := EncodeHello("node", "alice")
	if err != nil {
		t.Fatalf("EncodeHello: %v", err)
	}
	cases := map[string][]byte{
		"short":         {},
		"truncated":     valid[:len(valid)-1],
		"extra":         append(append([]byte{}, valid...), 'x'),
		"bad mode":      append([]byte{9, 5}, []byte("alice")...),
		"oversized len": {ModeNode, MaxNameSize + 1},
		"invalid utf8":  {ModeNode, 1, 0xff},
	}
	for name, payload := range cases {
		if _, _, err := DecodeHello(payload); err == nil {
			t.Fatalf("%s: DecodeHello should fail", name)
		}
	}
}

func TestPongPayloadRoundTrip(t *testing.T) {
	want := time.Date(2026, 12, 5, 20, 40, 49, 431350210, time.UTC)
	got, err := DecodePong(EncodePong(want))
	if err != nil {
		t.Fatalf("DecodePong: %v", err)
	}
	if !got.Equal(want) {
		t.Fatalf("round trip = %v, want %v", got, want)
	}
	if _, err := DecodePong(nil); err == nil {
		t.Fatal("empty PONG payload must not decode")
	}
	if _, err := DecodePong(make([]byte, 7)); err == nil {
		t.Fatal("short PONG payload must not decode")
	}
}

func TestAckPayloadRoundTrip(t *testing.T) {
	checksum := strings.Repeat("ab", 32)
	payload, err := EncodeAck(checksum)
	if err != nil {
		t.Fatalf("EncodeAck: %v", err)
	}
	if len(payload) != 32 {
		t.Fatalf("ack payload = %d bytes, want 32", len(payload))
	}
	got, err := DecodeAck(payload)
	if err != nil {
		t.Fatalf("DecodeAck: %v", err)
	}
	if got != checksum {
		t.Fatalf("round trip = %q, want %q", got, checksum)
	}
}

func TestAckPayloadErrors(t *testing.T) {
	if _, err := EncodeAck("not-hex"); err == nil {
		t.Fatal("non-hex checksum must not encode")
	}
	if _, err := EncodeAck("abcd"); err == nil {
		t.Fatal("short checksum must not encode")
	}
	if _, err := DecodeAck(make([]byte, 31)); err == nil {
		t.Fatal("short ack payload must not decode")
	}
}

func TestRejectPayloadRoundTrip(t *testing.T) {
	payload, err := EncodeReject(RejectUnknownPeer)
	if err != nil {
		t.Fatalf("EncodeReject: %v", err)
	}
	reason, err := DecodeReject(payload)
	if err != nil {
		t.Fatalf("DecodeReject: %v", err)
	}
	if reason != RejectUnknownPeer ||
		RejectReasonName(reason) != "unknown_peer" {
		t.Fatalf("round trip reason = %d (%q)", reason,
			RejectReasonName(reason))
	}
}

func TestRejectPayloadErrors(t *testing.T) {
	if _, err := EncodeReject(RejectUnknownPeer + 1); err == nil {
		t.Fatal("unknown reject reason must not encode")
	}
	if _, err := DecodeReject(nil); err == nil {
		t.Fatal("empty reject payload must not decode")
	}
	if _, err := DecodeReject([]byte{9}); err == nil {
		t.Fatal("unknown reject reason must not decode")
	}
}
