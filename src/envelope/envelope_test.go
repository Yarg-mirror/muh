package envelope

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEnvelopeTypeString(t *testing.T) {
	tests := []struct {
		t    EnvelopeType
		want string
	}{
		{HELLO, "HELLO"},
		{PING, "PING"},
		{PONG, "PONG"},
		{MSG, "MSG"},
		{MSG_ACK, "MSG_ACK"},
		{PEERS, "PEERS"},
		{HELLO_ACK, "HELLO_ACK"},
		{REJECT, "REJECT"},
		{EnvelopeType(99), "UNKNOWN"},
	}
	for _, tt := range tests {
		if got := tt.t.String(); got != tt.want {
			t.Errorf("EnvelopeType(%d).String() = %q, want %q", tt.t, got, tt.want)
		}
	}
}

func TestNewEnvelope(t *testing.T) {
	e := New(MSG)

	if e.Type != MSG {
		t.Errorf("Type = %v, want MSG", e.Type)
	}
	if len(e.Payload) != 0 {
		t.Errorf("Payload len = %d, want 0", len(e.Payload))
	}
	if e.Sender != "" {
		t.Errorf("Sender = %q, want empty", e.Sender)
	}
	if e.Seq != 0 {
		t.Errorf("Seq = %d, want 0", e.Seq)
	}
	// Timestamp should be non-zero and UTC
	if e.Timestamp.IsZero() {
		t.Errorf("Timestamp should be non-zero")
	}
	if e.Timestamp.Location() != time.UTC {
		t.Errorf("Timestamp location should be UTC, got %v", e.Timestamp.Location())
	}
	if e.Timestamp.After(time.Now().UTC().Add(time.Minute)) {
		t.Errorf("Timestamp is too far in the future: %v", e.Timestamp)
	}
}

func TestEnvelopeJSONRoundTrip(t *testing.T) {
	e := &Envelope{
		Type:      MSG,
		Payload:   []byte("hello world"),
		Sender:    "node-1",
		Recipient: "node-2",
		Timestamp: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
		Seq:       42,
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded Envelope
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if decoded.Type != MSG {
		t.Errorf("decoded Type = %v, want MSG", decoded.Type)
	}
	if string(decoded.Payload) != "hello world" {
		t.Errorf("decoded Payload = %q, want hello world", decoded.Payload)
	}
	if decoded.Sender != "node-1" {
		t.Errorf("decoded Sender = %q, want node-1", decoded.Sender)
	}
	if decoded.Recipient != "node-2" {
		t.Errorf("decoded Recipient = %q, want node-2", decoded.Recipient)
	}
	if decoded.Seq != 42 {
		t.Errorf("decoded Seq = %d, want 42", decoded.Seq)
	}
	if decoded.Timestamp.Location() != time.UTC {
		t.Errorf("decoded Timestamp location = %v, want UTC", decoded.Timestamp.Location())
	}
}

func TestComputeChecksumDeterministic(t *testing.T) {
	payload := []byte("hello world")
	sender := "node-1"
	recipient := "node-2"
	timestamp := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

	a := ComputeChecksum(payload, sender, recipient, timestamp)
	b := ComputeChecksum(payload, sender, recipient, timestamp)
	if a != b {
		t.Errorf("ComputeChecksum is not deterministic: %q != %q", a, b)
	}
	if len(a) != 64 {
		t.Errorf("checksum length = %d, want 64 hex chars", len(a))
	}
}

func TestComputeChecksumDiffersOnInputChange(t *testing.T) {
	timestamp := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

	a := ComputeChecksum([]byte("hello"), "alice", "bob", timestamp)
	b := ComputeChecksum([]byte("hello"), "carol", "bob", timestamp)
	if a == b {
		t.Error("changing sender should change checksum")
	}

	c := ComputeChecksum([]byte("hello"), "alice", "bob", timestamp)
	d := ComputeChecksum([]byte("hello"), "alice", "carol", timestamp)
	if c == d {
		t.Error("changing recipient should change checksum")
	}

	e := ComputeChecksum([]byte("hello"), "alice", "bob", timestamp)
	f := ComputeChecksum([]byte("world"), "alice", "bob", timestamp)
	if e == f {
		t.Error("changing payload should change checksum")
	}

	g := ComputeChecksum([]byte("hello"), "alice", "bob", time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC))
	h := ComputeChecksum([]byte("hello"), "alice", "bob", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if g == h {
		t.Error("changing timestamp should change checksum")
	}
}

func TestSetChecksum(t *testing.T) {
	e := &Envelope{
		Type:      MSG,
		Payload:   []byte("hello world"),
		Sender:    "node-1",
		Recipient: "node-2",
		Timestamp: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
		Seq:       42,
	}
	if e.Checksum != "" {
		t.Errorf("Checksum should be empty before SetChecksum, got %q", e.Checksum)
	}
	e.SetChecksum()
	if e.Checksum == "" {
		t.Error("Checksum should not be empty after SetChecksum")
	}
	want := ComputeChecksum(e.Payload, e.Sender, e.Recipient, e.Timestamp)
	if e.Checksum != want {
		t.Errorf("Checksum = %q, want %q", e.Checksum, want)
	}
}

func TestEnvelopeValidateSuccess(t *testing.T) {
	e := &Envelope{
		Type:      MSG,
		Payload:   []byte("hello world"),
		Sender:    "node-1",
		Recipient: "node-2",
		Timestamp: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
		Seq:       42,
	}
	e.SetChecksum()
	if err := e.Validate(); err != nil {
		t.Errorf("Validate() error: %v, want nil", err)
	}
}

func TestEnvelopeValidateMissingChecksum(t *testing.T) {
	e := &Envelope{
		Type:      MSG,
		Payload:   []byte("hello world"),
		Sender:    "node-1",
		Recipient: "node-2",
		Timestamp: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
		Seq:       42,
	}
	if err := e.Validate(); err == nil {
		t.Errorf("Validate() should fail with missing checksum, got nil")
	}
}

func TestEnvelopeValidateRejectsRecipientTamper(t *testing.T) {
	e := &Envelope{
		Type:      MSG,
		Payload:   []byte("hello world"),
		Sender:    "node-1",
		Recipient: "node-2",
		Timestamp: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
		Seq:       42,
	}
	e.SetChecksum()
	e.Recipient = "node-3"
	if err := e.Validate(); err == nil {
		t.Errorf("Validate() should fail after recipient tampering")
	}
}

func TestEnvelopeValidateInvalidChecksum(t *testing.T) {
	e := &Envelope{
		Type:      MSG,
		Payload:   []byte("hello world"),
		Sender:    "node-1",
		Recipient: "node-2",
		Timestamp: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
		Seq:       42,
	}
	e.SetChecksum()
	// Tamper with checksum
	e.Checksum = "0000000000000000000000000000000000000000000000000000000000000000"
	if err := e.Validate(); err == nil {
		t.Errorf("Validate() should fail with invalid checksum, got nil")
	}
}
