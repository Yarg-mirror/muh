package envelope

import "time"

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
