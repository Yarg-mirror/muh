package envelope

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// EnvelopeType identifies the purpose of a message.
type EnvelopeType int

const (
	HELLO     EnvelopeType = iota // discovery handshake
	PING                          // liveness check
	PONG                          // liveness response
	MSG                           // chat payload
	MSG_ACK                       // delivery acknowledgement
	PEERS                         // peer list exchange
	HELLO_ACK                     // handshake response
	REJECT                        // rejected unknown peer or envelope
)
const InvalidType EnvelopeType = -1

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
	case MSG_ACK:
		return "MSG_ACK"
	case PEERS:
		return "PEERS"
	case HELLO_ACK:
		return "HELLO_ACK"
	case REJECT:
		return "REJECT"
	default:
		return "UNKNOWN"
	}
}

// parseEnvelopeType converts a string envelope type name back to an
// EnvelopeType, matching the names produced by EnvelopeType.String.
func parseEnvelopeType(name string) (EnvelopeType, bool) {
	switch name {
	case "HELLO":
		return HELLO, true
	case "PING":
		return PING, true
	case "PONG":
		return PONG, true
	case "MSG":
		return MSG, true
	case "MSG_ACK":
		return MSG_ACK, true
	case "PEERS":
		return PEERS, true
	case "HELLO_ACK":
		return HELLO_ACK, true
	case "REJECT":
		return REJECT, true
	}
	return InvalidType, false
}

// Envelope wraps a message payload with its type and metadata.
type Envelope struct {
	Type        EnvelopeType `json:"type"`
	Payload     []byte       `json:"payload"`
	Sender      string       `json:"sender"`
	Recipient   string       `json:"recipient"`
	Timestamp   time.Time    `json:"timestamp"`
	Seq         uint64       `json:"seq"`
	Checksum    string       `json:"checksum"`
	SenderID    [16]byte     `json:"-"`
	RecipientID [16]byte     `json:"-"`
	Nonce       [12]byte     `json:"-"`
	Flags       uint8        `json:"-"`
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

// ComputeChecksum generates the SHA-256 checksum of sender, recipient,
// payload, and timestamp. It returns the hex-encoded digest.
func ComputeChecksum(payload []byte, sender, recipient string, timestamp time.Time) string {
	h := sha256.New()
	h.Write([]byte(sender))
	h.Write([]byte(recipient))
	h.Write(payload)
	h.Write([]byte(timestamp.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(h.Sum(nil))
}

// SetChecksum computes and sets the checksum on the envelope,
// based on its current Payload, Sender, Recipient, and Timestamp.
func (e *Envelope) SetChecksum() {
	e.Checksum = ComputeChecksum(e.Payload, e.Sender, e.Recipient, e.Timestamp)
}

// Validate checks that the envelope's Checksum field matches the computed
// SHA-256 digest of sender, recipient, payload, and timestamp. Returns an
// error if the checksum is missing, wrong length, or does not match.
func (e *Envelope) Validate() error {
	if e.Checksum == "" {
		return errors.New("envelope Checksum is empty")
	}
	if len(e.Checksum) != 64 { // SHA-256 hex length
		return errors.New("checksum length must be 64 hex characters (SHA-256)")
	}
	computed := ComputeChecksum(e.Payload, e.Sender, e.Recipient, e.Timestamp)
	if e.Checksum != computed {
		return fmt.Errorf("checksum mismatch for envelope type %s: got %s, want %s", e.Type.String(), e.Checksum, computed)
	}
	return nil
}

// MarshalJSON returns a JSON representation of the envelope suitable for UDP transport.
func (e *Envelope) MarshalJSON() ([]byte, error) {
	type envelopeJSON struct {
		Type      string `json:"type"`
		Payload   string `json:"payload"`
		Sender    string `json:"sender"`
		Recipient string `json:"recipient"`
		Timestamp string `json:"timestamp"`
		Seq       uint64 `json:"seq"`
		Checksum  string `json:"checksum"`
	}
	m := envelopeJSON{
		Type:      e.Type.String(),
		Payload:   string(e.Payload),
		Sender:    e.Sender,
		Recipient: e.Recipient,
		Timestamp: e.Timestamp.Format(time.RFC3339Nano),
		Seq:       e.Seq,
		Checksum:  e.Checksum,
	}
	return json.Marshal(m)
}

// UnmarshalJSON parses an envelope JSON object into *Envelope.
func (e *Envelope) UnmarshalJSON(b []byte) error {
	type envelopeJSON struct {
		Type      string `json:"type"`
		Payload   string `json:"payload"`
		Sender    string `json:"sender"`
		Recipient string `json:"recipient"`
		Timestamp string `json:"timestamp"`
		Seq       uint64 `json:"seq"`
		Checksum  string `json:"checksum"`
	}
	var raw envelopeJSON
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	// Parse string type back to EnvelopeType enum
	t, ok := parseEnvelopeType(raw.Type)
	if !ok {
		return fmt.Errorf("Envelope type Unknown: %q", raw.Type)
	}
	e.Type = t
	if raw.Payload != "" {
		e.Payload = []byte(raw.Payload)
	} else {
		e.Payload = []byte{}
	}
	e.Sender = raw.Sender
	e.Recipient = raw.Recipient
	if raw.Timestamp != "" {
		ts, err := time.Parse(time.RFC3339Nano, raw.Timestamp)
		if err != nil {
			return err
		}
		e.Timestamp = ts
	} else {
		e.Timestamp = time.Time{}
	}
	e.Seq = raw.Seq
	e.Checksum = raw.Checksum
	return nil
}
