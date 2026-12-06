package envelope

import (
	"bytes"
	"testing"
	"time"
)

func testBinaryEnvelope() *Envelope {
	return &Envelope{
		Type:        MSG,
		Payload:     []byte("hello binary"),
		Sender:      "alpha",
		Recipient:   "bravo",
		Timestamp:   time.Date(2026, 12, 5, 1, 2, 3, 456789000, time.UTC),
		Seq:         7,
		SenderID:    Fingerprint("127.0.0.1:34568"),
		RecipientID: Fingerprint("127.0.0.1:34569"),
		Nonce:       [12]byte{1, 2, 3},
		Flags:       0x01,
	}
}

func TestBinaryRoundTrip(t *testing.T) {
	original := testBinaryEnvelope()
	data, err := original.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary failed: %v", err)
	}
	if len(data) != BinaryHeaderSize+len(original.Payload) {
		t.Fatalf("binary length = %d, want %d", len(data),
			BinaryHeaderSize+len(original.Payload))
	}
	if string(data[:4]) != BinaryMagic || data[4] != BinaryVersion {
		t.Fatalf("bad binary header: %x", data[:5])
	}

	var decoded Envelope
	if err := decoded.UnmarshalBinary(data); err != nil {
		t.Fatalf("UnmarshalBinary failed: %v", err)
	}
	if err := decoded.ValidateBinary(); err != nil {
		t.Fatalf("ValidateBinary failed: %v", err)
	}
	if decoded.Type != original.Type || string(decoded.Payload) != string(original.Payload) ||
		decoded.SenderID != original.SenderID ||
		decoded.RecipientID != original.RecipientID ||
		decoded.Timestamp != original.Timestamp ||
		decoded.Seq != original.Seq || decoded.Nonce != original.Nonce ||
		decoded.Flags != original.Flags || decoded.Checksum != original.Checksum {
		t.Fatalf("binary round trip mismatch: %+v", decoded)
	}
}

func TestBinaryChecksumDetectsTampering(t *testing.T) {
	original := testBinaryEnvelope()
	data, err := original.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary failed: %v", err)
	}

	tamperedPayload := append([]byte(nil), data...)
	tamperedPayload[len(tamperedPayload)-1] ^= 0xff
	var env Envelope
	if err := env.UnmarshalBinary(tamperedPayload); err != nil {
		t.Fatalf("UnmarshalBinary failed: %v", err)
	}
	if err := env.ValidateBinary(); err == nil {
		t.Fatal("tampered payload must fail binary checksum")
	}

	tamperedHeader := append([]byte(nil), data...)
	tamperedHeader[5] = byte(REJECT)
	if err := env.UnmarshalBinary(tamperedHeader); err != nil {
		t.Fatalf("UnmarshalBinary header failed: %v", err)
	}
	if err := env.ValidateBinary(); err == nil {
		t.Fatal("tampered type must fail binary checksum")
	}
}

func TestBinaryPayloadLimit(t *testing.T) {
	env := testBinaryEnvelope()
	env.Payload = make([]byte, BinaryMaxPayload)
	if _, err := env.MarshalBinary(); err != nil {
		t.Fatalf("max payload must fit: %v", err)
	}
	env.Payload = make([]byte, BinaryMaxPayload+1)
	if _, err := env.MarshalBinary(); err == nil {
		t.Fatal("oversized payload must be rejected")
	}
}

func TestBinaryRejectsMalformedData(t *testing.T) {
	env := testBinaryEnvelope()
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary failed: %v", err)
	}
	cases := map[string][]byte{
		"short":   data[:BinaryHeaderSize-1],
		"magic":   append([]byte("XXXX"), data[4:]...),
		"version": append(append([]byte(nil), data[:4]...), append([]byte{BinaryVersion + 1}, data[5:]...)...),
		"length":  data[:len(data)-1],
	}
	for name, input := range cases {
		var got Envelope
		if err := got.UnmarshalBinary(input); err == nil {
			t.Errorf("%s: expected unmarshal error", name)
		}
	}
}

func TestFingerprintStable(t *testing.T) {
	first := Fingerprint("127.0.0.1:34568")
	second := Fingerprint("127.0.0.1:34568")
	third := Fingerprint("127.0.0.1:34569")
	if first != second || first == third {
		t.Fatal("fingerprint is not stable or not distinct")
	}
}

func TestBinaryHeaderSize(t *testing.T) {
	env := testBinaryEnvelope()
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary failed: %v", err)
	}
	if !bytes.HasPrefix(data, []byte(BinaryMagic)) {
		t.Fatal("missing binary magic")
	}
	if BinaryHeaderSize != 102 {
		t.Fatalf("header size = %d, want 102", BinaryHeaderSize)
	}
}
