package envelope

import (
	"bytes"
	"strings"
	"testing"
)

func TestChangeNameTypeNames(t *testing.T) {
	if got := CHANGENAME.String(); got != "CHANGENAME" {
		t.Fatalf("CHANGENAME.String() = %q, want CHANGENAME", got)
	}
	if got := CHANGENAME_ACK.String(); got != "CHANGENAME_ACK" {
		t.Fatalf("CHANGENAME_ACK.String() = %q, want CHANGENAME_ACK", got)
	}
}

func TestChangeNameCodecRoundTrip(t *testing.T) {
	payload, err := EncodeChangeName("robert")
	if err != nil {
		t.Fatalf("encode change name: %v", err)
	}
	name, err := DecodeChangeName(payload)
	if err != nil {
		t.Fatalf("decode change name: %v", err)
	}
	if name != "robert" {
		t.Fatalf("decoded name = %q, want robert", name)
	}
	env := &Envelope{Type: CHANGENAME, Payload: payload}
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal CHANGENAME envelope: %v", err)
	}
	decoded := &Envelope{}
	if err := decoded.UnmarshalBinary(data); err != nil {
		t.Fatalf("unmarshal CHANGENAME envelope: %v", err)
	}
	if decoded.Type != CHANGENAME || !bytes.Equal(decoded.Payload, payload) {
		t.Fatalf("round trip type=%v payload=%q", decoded.Type, decoded.Payload)
	}
	ackEnv := &Envelope{Type: CHANGENAME_ACK, Payload: EncodeChangeNameAck()}
	ackData, err := ackEnv.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal CHANGENAME_ACK envelope: %v", err)
	}
	ackDecoded := &Envelope{}
	if err := ackDecoded.UnmarshalBinary(ackData); err != nil {
		t.Fatalf("unmarshal CHANGENAME_ACK envelope: %v", err)
	}
	if ackDecoded.Type != CHANGENAME_ACK {
		t.Fatalf("ack round trip type = %v, want CHANGENAME_ACK", ackDecoded.Type)
	}
	if err := DecodeChangeNameAck(ackDecoded.Payload); err != nil {
		t.Fatalf("decode change name ack: %v", err)
	}
}

func TestEncodeChangeNameRejects(t *testing.T) {
	cases := map[string]string{
		"empty":        "",
		"too long":     strings.Repeat("a", MaxNameSize+1),
		"invalid utf8": "\xff\xfe",
	}
	for label, name := range cases {
		if _, err := EncodeChangeName(name); err == nil {
			t.Fatalf("encode %s: got no error, want rejection", label)
		}
	}
}

func TestDecodeChangeNameRejects(t *testing.T) {
	cases := map[string][]byte{
		"empty":        {},
		"too long":     []byte(strings.Repeat("a", MaxNameSize+1)),
		"invalid utf8": {0xff, 0xfe},
	}
	for label, payload := range cases {
		if _, err := DecodeChangeName(payload); err == nil {
			t.Fatalf("decode %s: got no error, want rejection", label)
		}
	}
	if err := DecodeChangeNameAck([]byte("x")); err == nil {
		t.Fatal("decode non-empty ack: got no error, want rejection")
	}
}
