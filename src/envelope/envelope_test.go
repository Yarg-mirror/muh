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
		{GOODBYE, "GOODBYE"},
		{EnvelopeType(99), "UNKNOWN"},
	}
	for _, tt := range tests {
		if got := tt.t.String(); got != tt.want {
			t.Errorf("EnvelopeType(%d).String() = %q, want %q", tt.t, got, tt.want)
		}
	}
}

func TestNewEnvelope(t *testing.T) {
	env := New(MSG)

	if env.Type != MSG {
		t.Errorf("Type = %v, want MSG", env.Type)
	}
	if len(env.Payload) != 0 {
		t.Errorf("Payload len = %d, want 0", len(env.Payload))
	}
	if env.Sender != "" {
		t.Errorf("Sender = %q, want empty", env.Sender)
	}
	if env.Seq != 0 {
		t.Errorf("Seq = %d, want 0", env.Seq)
	}
	// Timestamp should be non-zero and UTC
	if env.Timestamp.IsZero() {
		t.Errorf("Timestamp should be non-zero")
	}
	if env.Timestamp.Location() != time.UTC {
		t.Errorf("Timestamp location should be UTC, got %v", env.Timestamp.Location())
	}
	if env.Timestamp.After(time.Now().UTC().Add(time.Minute)) {
		t.Errorf("Timestamp is too far in the future: %v", env.Timestamp)
	}
}
