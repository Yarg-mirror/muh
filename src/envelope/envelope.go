package envelope

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// EnvelopeType identifies the purpose of a message.
type EnvelopeType int

const (
	HELLO EnvelopeType = iota // discovery handshake
	PING                      // liveness check
	PONG                      // liveness response
	MSG                       // chat payload
	ACK                       // delivery acknowledgement
	PEERS                     // peer list exchange
)

// String returns a human-readable name for the envelope type.
func (t EnvelopeType) String() string {
	switch t {
	case HELLO:
		return "HELLO"
	case PING:
		return "PING"
	case PONG:
		return "PONG"
	case MSG:
		return "MSG"
	case ACK:
		return "ACK"
	case PEERS:
		return "PEERS"
	default:
		return "UNKNOWN"
	}
}

// Envelope wraps a message payload with its type and metadata.
type Envelope struct {
	Type      EnvelopeType `json:"type"`
	Payload   []byte       `json:"payload"`
	Sender    string       `json:"sender"`
	Timestamp time.Time    `json:"timestamp"`
	Seq       uint64       `json:"seq"`
	Checksum  string       `json:"checksum"`
}

// New creates a new Envelope of the given type with a zero timestamp,
// zero sequence number, empty sender, and empty payload.
func New(t EnvelopeType) *Envelope {
	return &Envelope{
		Type:      t,
		Payload:   []byte{},
		Sender:    "",
		Timestamp: time.Now().UTC(),
		Seq:       0,
	}
}

// ComputeChecksum generates the MD5 checksum of the payload,
// sender, and timestamp. It returns the hex-encoded digest.
func ComputeChecksum(payload []byte, sender string, timestamp time.Time) string {
	h := md5.New()
	h.Write(payload)
	h.Write([]byte(sender))
	h.Write([]byte(timestamp.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(h.Sum(nil))
}

// SetChecksum computes and sets the checksum on the envelope,
// based on its current Payload, Sender, and Timestamp.
func (e *Envelope) SetChecksum() {
	e.Checksum = ComputeChecksum(e.Payload, e.Sender, e.Timestamp)
}

// Validate checks that the envelope's Checksum field matches the computed MD5 digest
// of payload, sender, and timestamp. Returns an error if the checksum is missing,
// wrong length, or does not match.
func (e *Envelope) Validate() error {
	if e.Checksum == "" {
		return errors.New("envelope Checksum is empty")
	}
	computed := ComputeChecksum(e.Payload, e.Sender, e.Timestamp)
	if len(e.Checksum) != 32 {
		return errors.New("checksum length must be 32 hex characters (MD5)")
	}
	if string(e.Checksum) != computed {
		return fmt.Errorf("checksum mismatch for envelope type %s: got %s, want %s", e.Type.String(), e.Checksum, computed)
	}
	return nil
}
