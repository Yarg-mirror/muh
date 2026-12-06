package envelope

import (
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
		{PEERS_ACK, "PEERS_ACK"},
		{ENDPOINT_QUERY, "ENDPOINT_QUERY"},
		{ENDPOINT_REPLY, "ENDPOINT_REPLY"},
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
