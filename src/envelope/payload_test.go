package envelope

import (
	"strings"
	"testing"
	"time"
)

func TestHelloPayloadRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		name      string
		peerCount int
	}{
		{"node", "alice", 0},
		{"headless", strings.Repeat("a", MaxNameSize), 200},
		{"node", "", 65535},
	} {
		payload, err := EncodeHello(tc.mode, tc.name, tc.peerCount)
		if err != nil {
			t.Fatalf("EncodeHello(%q, %q, %d): %v",
				tc.mode, tc.name, tc.peerCount, err)
		}
		mode, name, peerCount, err := DecodeHello(payload)
		if err != nil {
			t.Fatalf("DecodeHello: %v", err)
		}
		if mode != tc.mode || name != tc.name || peerCount != tc.peerCount {
			t.Fatalf("round trip = (%q, %q, %d), want (%q, %q, %d)",
				mode, name, peerCount, tc.mode, tc.name, tc.peerCount)
		}
	}
}

func TestHelloPayloadErrors(t *testing.T) {
	if _, err := EncodeHello("node", strings.Repeat("a", MaxNameSize+1), 0); err == nil {
		t.Fatal("name above limit must not encode")
	}
	if _, err := EncodeHello("bogus", "alice", 0); err == nil {
		t.Fatal("unknown mode must not encode")
	}
	if _, err := EncodeHello("node", "alice", -1); err == nil {
		t.Fatal("negative peer count must not encode")
	}
	if _, err := EncodeHello("node", "alice", 65536); err == nil {
		t.Fatal("peer count above u16 must not encode")
	}

	valid, err := EncodeHello("node", "alice", 1)
	if err != nil {
		t.Fatalf("EncodeHello: %v", err)
	}
	cases := map[string][]byte{
		"short":         {},
		"truncated":     valid[:len(valid)-1],
		"extra":         append(append([]byte{}, valid...), 'x'),
		"bad mode":      append([]byte{9, 5, 0, 0}, []byte("alice")...),
		"oversized len": {ModeNode, MaxNameSize + 1, 0, 0},
		"invalid utf8":  {ModeNode, 1, 0, 0, 0xff},
	}
	for name, payload := range cases {
		if _, _, _, err := DecodeHello(payload); err == nil {
			t.Fatalf("%s: DecodeHello should fail", name)
		}
	}
}

func TestPongPayloadRoundTrip(t *testing.T) {
	want := time.Date(2026, 12, 5, 20, 40, 49, 431350210, time.UTC)
	payload, err := EncodePong(want, 42)
	if err != nil {
		t.Fatalf("EncodePong: %v", err)
	}
	if len(payload) != 10 {
		t.Fatalf("pong payload = %d bytes, want 10", len(payload))
	}
	got, count, err := DecodePong(payload)
	if err != nil {
		t.Fatalf("DecodePong: %v", err)
	}
	if !got.Equal(want) || count != 42 {
		t.Fatalf("round trip = (%v, %d), want (%v, 42)", got, count, want)
	}
	if _, _, err := DecodePong(nil); err == nil {
		t.Fatal("empty PONG payload must not decode")
	}
	if _, _, err := DecodePong(make([]byte, 9)); err == nil {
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
	cases := map[uint8]string{
		RejectUnknownPeer: "unknown_peer",
		RejectFull:        "full",
	}
	for want, name := range cases {
		payload, err := EncodeReject(want)
		if err != nil {
			t.Fatalf("EncodeReject(%d): %v", want, err)
		}
		reason, err := DecodeReject(payload)
		if err != nil {
			t.Fatalf("DecodeReject(%d): %v", want, err)
		}
		if reason != want || RejectReasonName(reason) != name {
			t.Fatalf("round trip reason = %d (%q), want %d (%q)",
				reason, RejectReasonName(reason), want, name)
		}
	}
}

func TestRejectPayloadErrors(t *testing.T) {
	if _, err := EncodeReject(RejectFull + 1); err == nil {
		t.Fatal("unknown reject reason must not encode")
	}
	if _, err := DecodeReject(nil); err == nil {
		t.Fatal("empty reject payload must not decode")
	}
	if _, err := DecodeReject([]byte{9}); err == nil {
		t.Fatal("unknown reject reason must not decode")
	}
}
