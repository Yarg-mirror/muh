package server

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/store"
)

func messageEnvelopeLen(sender, recipient, text string) int {
	e := &envelope.Envelope{
		Type:      envelope.MSG,
		Payload:   []byte(text),
		Sender:    sender,
		Recipient: recipient,
		Timestamp: time.Date(2026, 12, 4, 12, 34, 56, 123456789, time.UTC),
	}
	e.SetChecksum()
	data, err := e.MarshalJSON()
	if err != nil {
		panic(err)
	}
	return len(data)
}

func TestMaxMessageEnvelopeBoundaries(t *testing.T) {
	sender := strings.Repeat("a", MaxNameSize)
	recipient := strings.Repeat("b", MaxNameSize)

	if got := messageEnvelopeLen(sender, recipient, "a"); got != 218 {
		t.Fatalf("minimum envelope = %d, want 218", got)
	}
	if got := messageEnvelopeLen(sender, recipient, strings.Repeat("a", 1035)); got != MaxMessageSize {
		t.Fatalf("best-case limit envelope = %d, want %d", got, MaxMessageSize)
	}
	if got := messageEnvelopeLen(sender, recipient, strings.Repeat("a", 1036)); got <= MaxMessageSize {
		t.Fatalf("1036 ASCII bytes must not fit: envelope = %d", got)
	}

	if got := messageEnvelopeLen(sender, recipient, strings.Repeat("<", 172)); got > MaxMessageSize {
		t.Fatalf("172 worst-case bytes must fit: envelope = %d", got)
	}
	if got := messageEnvelopeLen(sender, recipient, strings.Repeat("<", 173)); got <= MaxMessageSize {
		t.Fatalf("173 worst-case bytes must not fit: envelope = %d", got)
	}

	mixed := strings.Repeat("<", 172) + strings.Repeat("a", 3)
	if got := messageEnvelopeLen(sender, recipient, mixed); got != MaxMessageSize {
		t.Fatalf("mixed limit envelope = %d, want %d", got, MaxMessageSize)
	}
	if got := messageEnvelopeLen(sender, recipient, mixed+"a"); got <= MaxMessageSize {
		t.Fatalf("one extra mixed byte must not fit: envelope = %d", got)
	}
}

func TestValidateName(t *testing.T) {
	valid := []string{
		strings.Repeat("a", MaxNameSize),
		strings.Repeat("é", 8), // 16 UTF-8 bytes
	}
	for _, name := range valid {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) = %v, want nil", name, err)
		}
	}

	invalid := []string{
		"",
		strings.Repeat("a", MaxNameSize+1),
		strings.Repeat("é", 9), // 18 UTF-8 bytes
		string([]byte{0xff}),
	}
	for _, name := range invalid {
		if err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) = nil, want error", name)
		}
	}
}

func TestLearnPeerRejectsInvalidName(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59999}
	srv.learnPeer(addr, strings.Repeat("x", MaxNameSize+1), ModeNode)
	if peers := srv.PeerInfos(); len(peers) != 0 {
		t.Fatalf("invalid name must not be learned: %+v", peers)
	}

	srv.learnPeer(addr, strings.Repeat("x", MaxNameSize), ModeNode)
	peers := srv.PeerInfos()
	if len(peers) != 1 || peers[0].Name != strings.Repeat("x", MaxNameSize) {
		t.Fatalf("valid name not learned: %+v", peers)
	}
}

type limitRecorder struct {
	msgs []string
}

func (r *limitRecorder) Record(sender, recipient, message, checksum, sentAt string, _ []byte) (store.Message, bool, error) {
	r.msgs = append(r.msgs, message)
	return store.Message{
		Sender:    sender,
		Recipient: recipient,
		Message:   message,
		Checksum:  checksum,
		SentAt:    sentAt,
	}, true, nil
}

func (r *limitRecorder) Deliver(string) error { return nil }

func (r *limitRecorder) snapshot() []string {
	return append([]string(nil), r.msgs...)
}

func TestSendMsgRejectsEnvelopeTooLarge(t *testing.T) {
	rec := &limitRecorder{}
	srv, err := New(0, rec, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59999"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	if err := srv.SendMsg(address, strings.Repeat("<", 1200)); err == nil {
		t.Fatal("oversized serialized envelope must be rejected")
	}
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("oversized message must not be recorded: %q", got)
	}

	if err := srv.SendMsg(address, strings.Repeat("a", 1000)); err != nil {
		t.Fatalf("1000 ASCII bytes should fit: %v", err)
	}
	if got := rec.snapshot(); len(got) != 1 || got[0] != strings.Repeat("a", 1000) {
		t.Fatalf("valid message not recorded: %d bytes", len(got))
	}
}
