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
		payload, err := EncodeHello(tc.mode, tc.name, tc.peerCount, nil)
		if err != nil {
			t.Fatalf("EncodeHello(%q, %q, %d): %v",
				tc.mode, tc.name, tc.peerCount, err)
		}
		mode, name, peerCount, pub, err := DecodeHello(payload)
		if err != nil {
			t.Fatalf("DecodeHello: %v", err)
		}
		if mode != tc.mode || name != tc.name || peerCount != tc.peerCount {
			t.Fatalf("round trip = (%q, %q, %d), want (%q, %q, %d)",
				mode, name, peerCount, tc.mode, tc.name, tc.peerCount)
		}
		if pub != nil {
			t.Fatalf("legacy HELLO pub = %x, want nil", pub)
		}
	}
}

func TestHelloPayloadErrors(t *testing.T) {
	if _, err := EncodeHello("node", strings.Repeat("a", MaxNameSize+1), 0, nil); err == nil {
		t.Fatal("name above limit must not encode")
	}
	if _, err := EncodeHello("bogus", "alice", 0, nil); err == nil {
		t.Fatal("unknown mode must not encode")
	}
	if _, err := EncodeHello("node", "alice", -1, nil); err == nil {
		t.Fatal("negative peer count must not encode")
	}
	if _, err := EncodeHello("node", "alice", 65536, nil); err == nil {
		t.Fatal("peer count above u16 must not encode")
	}
	if _, err := EncodeHello("node", "alice", 0, []byte{1, 2, 3}); err == nil {
		t.Fatal("short public key must not encode")
	}

	valid, err := EncodeHello("node", "alice", 1, nil)
	if err != nil {
		t.Fatalf("EncodeHello: %v", err)
	}
	cases := map[string][]byte{
		"short":         {},
		"truncated":     valid[:len(valid)-1],
		"extra":         append(append([]byte{}, valid...), 'x'),
		"bad mode":      append([]byte{9, 5, 0, 0}, []byte("alice")...),
		"oversized len": {0, MaxNameSize + 1, 0, 0},
		"invalid utf8":  {0, 1, 0, 0, 0xff},
	}
	for name, payload := range cases {
		if _, _, _, _, err := DecodeHello(payload); err == nil {
			t.Fatalf("%s: DecodeHello should fail", name)
		}
	}
}

func TestHelloPayloadWithPubKeyRoundTrip(t *testing.T) {
	pub := make([]byte, 32)
	for i := range pub {
		pub[i] = byte(i + 1)
	}
	payload, err := EncodeHello(ModeNode, "alice", 3, pub)
	if err != nil {
		t.Fatalf("EncodeHello with pub: %v", err)
	}
	mode, name, count, gotPub, err := DecodeHello(payload)
	if err != nil {
		t.Fatalf("DecodeHello: %v", err)
	}
	if mode != ModeNode || name != "alice" || count != 3 {
		t.Fatalf("decoded = (%q, %q, %d)", mode, name, count)
	}
	if string(gotPub) != string(pub) {
		t.Fatalf("pub = %x, want %x", gotPub, pub)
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
	if string(decoded.Signature) != string(sig) {
		t.Fatalf("signature = %x, want %x", decoded.Signature, sig)
	}
	if err := decoded.ValidateBinary(); err != nil {
		t.Fatalf("ValidateBinary signed: %v", err)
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

func TestEndpointDiscoveryPayloads(t *testing.T) {
	nonce := [EndpointNonceSize]byte{1, 2, 3}
	query := EncodeEndpointQuery(nonce)
	gotNonce, err := DecodeEndpointQuery(query)
	if err != nil || gotNonce != nonce {
		t.Fatalf("query round trip = %v, %v", gotNonce, err)
	}
	if _, err := DecodeEndpointQuery(query[:len(query)-1]); err == nil {
		t.Fatal("short query must not decode")
	}

	reply, err := EncodeEndpointReply(nonce, "203.0.113.10:34900")
	if err != nil {
		t.Fatalf("encode reply: %v", err)
	}
	gotNonce, endpoint, err := DecodeEndpointReply(reply)
	if err != nil || gotNonce != nonce || endpoint != "203.0.113.10:34900" {
		t.Fatalf("reply round trip = %v %q %v", gotNonce, endpoint, err)
	}
	if _, err := EncodeEndpointReply(nonce, ""); err == nil {
		t.Fatal("empty endpoint must not encode")
	}
	if _, err := EncodeEndpointReply(nonce,
		string(make([]byte, MaxEndpointSize+1))); err == nil {
		t.Fatal("oversized endpoint must not encode")
	}
	if _, _, err := DecodeEndpointReply(nonce[:]); err == nil {
		t.Fatal("reply without endpoint must not decode")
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
