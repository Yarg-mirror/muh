package envelope

import (
	"strings"
	"testing"
	"time"
)

func TestHelloPayloadRoundTrip(t *testing.T) {
	testPub := make([]byte, 32)
	for _, tc := range []struct {
		mode      NodeMode
		name      string
		peerCount int
	}{
		{NodeModeNode, "alice", 0},
		{NodeModeHeadless, strings.Repeat("a", MaxNameSize), 200},
		{NodeModeNode, "", 65535},
	} {
		payload, err := EncodeHelloObserved(tc.mode, tc.name, tc.peerCount, testPub, "")
		if err != nil {
			t.Fatalf("EncodeHello(%q, %q, %d): %v",
				tc.mode, tc.name, tc.peerCount, err)
		}
		body, err := DecodeHello(payload)
		if err != nil {
			t.Fatalf("DecodeHello: %v", err)
		}
		if body.Mode != tc.mode || body.Name != tc.name || body.PeerCount != tc.peerCount {
			t.Fatalf("round trip = (%q, %q, %d), want (%q, %q, %d)",
				body.Mode, body.Name, body.PeerCount, tc.mode, tc.name, tc.peerCount)
		}
		if string(body.PubKey) != string(testPub) {
			t.Fatalf("HELLO pub = %x, want %x", body.PubKey, testPub)
		}
		if body.Observed != "" {
			t.Fatalf("HELLO observed = %q, want empty", body.Observed)
		}
	}
}

func TestHelloPayloadErrors(t *testing.T) {
	if _, err := EncodeHelloObserved(NodeModeNode, strings.Repeat("a", MaxNameSize+1), 0, nil, ""); err == nil {
		t.Fatal("name above limit must not encode")
	}
	if _, err := EncodeHelloObserved(NodeMode(99), "alice", 0, nil, ""); err == nil {
		t.Fatal("unknown mode must not encode")
	}
	if _, err := EncodeHelloObserved(NodeModeNode, "alice", -1, nil, ""); err == nil {
		t.Fatal("negative peer count must not encode")
	}
	if _, err := EncodeHelloObserved(NodeModeNode, "alice", 65536, nil, ""); err == nil {
		t.Fatal("peer count above u16 must not encode")
	}
	if _, err := EncodeHelloObserved(NodeModeNode, "alice", 0, []byte{1, 2, 3}, ""); err == nil {
		t.Fatal("short public key must not encode")
	}

	valid, err := EncodeHelloObserved(NodeModeNode, "alice", 1, make([]byte, 32), "")
	if err != nil {
		t.Fatalf("EncodeHello: %v", err)
	}
	cases := map[string][]byte{
		"short":         {},
		"truncated":     valid[:len(valid)-1],
		"extra":         append(append([]byte{}, valid...), strings.Repeat("x", MaxObservedSize+1)...),
		"bad mode":      append([]byte{9, 5, 0, 0}, []byte("alice")...),
		"oversized len": {0, MaxNameSize + 1, 0, 0},
		"invalid utf8":  {0, 1, 0, 0, 0xff},
	}
	for name, payload := range cases {
		if _, err := DecodeHello(payload); err == nil {
			t.Fatalf("%s: DecodeHello should fail", name)
		}
	}
}

func TestHelloPayloadWithPubKeyRoundTrip(t *testing.T) {
	pub := make([]byte, 32)
	for i := range pub {
		pub[i] = byte(i + 1)
	}
	payload, err := EncodeHelloObserved(NodeModeNode, "alice", 3, pub, "")
	if err != nil {
		t.Fatalf("EncodeHello with pub: %v", err)
	}
	body, err := DecodeHello(payload)
	if err != nil {
		t.Fatalf("DecodeHello: %v", err)
	}
	if body.Mode != NodeModeNode || body.Name != "alice" || body.PeerCount != 3 {
		t.Fatalf("decoded = (%q, %q, %d)", body.Mode, body.Name, body.PeerCount)
	}
	if string(body.PubKey) != string(pub) {
		t.Fatalf("pub = %x, want %x", body.PubKey, pub)
	}
	if body.Observed != "" {
		t.Fatalf("observed = %q, want empty without suffix", body.Observed)
	}
}

func TestHelloAckObservedRoundTrip(t *testing.T) {
	pub := make([]byte, 32)
	for i := range pub {
		pub[i] = byte(i + 1)
	}
	const observed = "203.0.113.9:54321"
	payload, err := EncodeHelloObserved(NodeModeNode, "alice", 3, pub, observed)
	if err != nil {
		t.Fatalf("EncodeHelloObserved: %v", err)
	}
	body, err := DecodeHello(payload)
	if err != nil {
		t.Fatalf("DecodeHello: %v", err)
	}
	if body.Mode != NodeModeNode || body.Name != "alice" || body.PeerCount != 3 {
		t.Fatalf("decoded = (%q, %q, %d)", body.Mode, body.Name, body.PeerCount)
	}
	if string(body.PubKey) != string(pub) {
		t.Fatalf("pub = %x, want %x", body.PubKey, pub)
	}
	if body.Observed != observed {
		t.Fatalf("observed = %q, want %q", body.Observed, observed)
	}
	if _, err := EncodeHelloObserved(NodeModeNode, "alice", 0, nil, observed); err == nil {
		t.Fatal("observed without pubkey must not encode")
	}
	if _, err := EncodeHelloObserved(NodeModeNode, "alice", 0, pub,
		strings.Repeat("a", MaxObservedSize+1)); err == nil {
		t.Fatal("observed above MaxObservedSize must not encode")
	}
	oversized := append(append([]byte{}, payload...),
		strings.Repeat("a", MaxObservedSize)...)
	if _, err := DecodeHello(oversized); err == nil {
		t.Fatal("oversized suffix must be rejected")
	}
}

func TestSignedTrailerStrippedOnUnmarshal(t *testing.T) {
	env := &Envelope{Type: HELLO, Flags: FlagsSigned, Payload: []byte("payload")}
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}
	sig := make([]byte, 64)
	for i := range sig {
		sig[i] = byte(255 - i)
	}
	decoded := &Envelope{}
	if err := decoded.UnmarshalBinary(append(append([]byte{}, data...), sig...)); err != nil {
		t.Fatalf("UnmarshalBinary signed: %v", err)
	}
	if string(decoded.Payload) != "payload" {
		t.Fatalf("payload = %q, want payload", decoded.Payload)
	}
	if decoded.Signature == nil || string(decoded.Signature[:]) != string(sig) {
		t.Fatalf("signature = %x, want %x", decoded.Signature, sig)
	}
	if err := decoded.ValidateBinary(); err != nil {
		t.Fatalf("ValidateBinary signed: %v", err)
	}
}

func TestPongPayloadRoundTrip(t *testing.T) {
	want := time.Date(2026, 12, 5, 20, 40, 49, 431350210, time.UTC)
	payload, err := EncodePongObserved(want, 42, "")
	if err != nil {
		t.Fatalf("EncodePong: %v", err)
	}
	if len(payload) != 10 {
		t.Fatalf("pong payload = %d bytes, want 10", len(payload))
	}
	got, count, gotObserved, err := DecodePong(payload)
	if err != nil {
		t.Fatalf("DecodePong: %v", err)
	}
	if !got.Equal(want) || count != 42 {
		t.Fatalf("round trip = (%v, %d), want (%v, 42)", got, count, want)
	}
	if gotObserved != "" {
		t.Fatalf("observed = %q, want empty for 10-byte payload", gotObserved)
	}
	if _, _, _, err := DecodePong(nil); err == nil {
		t.Fatal("empty PONG payload must not decode")
	}
	if _, _, _, err := DecodePong(make([]byte, 9)); err == nil {
		t.Fatal("short PONG payload must not decode")
	}
}

func TestPongObservedRoundTrip(t *testing.T) {
	want := time.Date(2026, 12, 5, 20, 40, 49, 431350210, time.UTC)
	const observed = "203.0.113.9:54321"
	payload, err := EncodePongObserved(want, 7, observed)
	if err != nil {
		t.Fatalf("EncodePongObserved: %v", err)
	}
	got, count, gotObserved, err := DecodePong(payload)
	if err != nil {
		t.Fatalf("DecodePong: %v", err)
	}
	if !got.Equal(want) || count != 7 || gotObserved != observed {
		t.Fatalf("round trip = (%v, %d, %q), want (%v, 7, %q)",
			got, count, gotObserved, want, observed)
	}
	if _, err := EncodePongObserved(want, 0,
		strings.Repeat("a", MaxObservedSize+1)); err == nil {
		t.Fatal("observed above MaxObservedSize must not encode")
	}
	oversized := append(append([]byte{}, payload...),
		strings.Repeat("a", MaxObservedSize)...)
	if _, _, _, err := DecodePong(oversized); err == nil {
		t.Fatal("oversized suffix must be rejected")
	}
}

func TestAckPayloadRoundTrip(t *testing.T) {
	checksum, err := ParseChecksumHex(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatalf("ParseChecksumHex: %v", err)
	}
	payload := EncodeAck(checksum)
	if len(payload) != 32 {
		t.Fatalf("ack payload = %d bytes, want 32", len(payload))
	}
	got, err := DecodeAck(payload)
	if err != nil {
		t.Fatalf("DecodeAck: %v", err)
	}
	if got != checksum {
		t.Fatalf("round trip = %v, want %v", got, checksum)
	}
}

func TestAckPayloadErrors(t *testing.T) {
	if _, err := ParseChecksumHex("not-hex"); err == nil {
		t.Fatal("non-hex checksum must not parse")
	}
	if _, err := ParseChecksumHex("abcd"); err == nil {
		t.Fatal("short checksum must not parse")
	}
	if _, err := DecodeAck(make([]byte, 31)); err == nil {
		t.Fatal("short ack payload must not decode")
	}
}

func TestRejectPayloadRoundTrip(t *testing.T) {
	cases := map[uint8]string{
		RejectUnknownPeer:         "unknown_peer",
		RejectFull:                "full",
		RejectUnknownSender:       "unknown_sender",
		RejectUserUnauthenticated: "user_unauthenticated",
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
	if _, err := EncodeReject(RejectUserUnauthenticated + 1); err == nil {
		t.Fatal("unknown reject reason must not encode")
	}
	if _, err := DecodeReject(nil); err == nil {
		t.Fatal("empty reject payload must not decode")
	}
	if _, err := DecodeReject([]byte{9}); err == nil {
		t.Fatal("unknown reject reason must not decode")
	}
}

func TestSignedEnvelopeOverMaxSizeRejected(t *testing.T) {
	env := &Envelope{Type: HELLO, Flags: FlagsSigned, Payload: make([]byte, 1100)}
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}
	data = append(data, make([]byte, 64)...)
	decoded := &Envelope{}
	if err := decoded.UnmarshalBinary(data); err == nil {
		t.Fatal("signed envelope over BinaryMaxSize must not decode")
	}
}
