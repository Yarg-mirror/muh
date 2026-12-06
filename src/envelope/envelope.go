// Package envelope defines the binary UDP envelope format and its payload codecs.
package envelope

import "time"

// EnvelopeType identifies the purpose of a message.
type EnvelopeType int

const (
	HELLO          EnvelopeType = iota // discovery handshake
	PING                               // liveness check
	PONG                               // liveness response
	MSG                                // chat payload
	MSG_ACK                            // delivery acknowledgement
	PEERS                              // peer list exchange
	HELLO_ACK                          // handshake response
	REJECT                             // rejected unknown peer or envelope
	PEERS_ACK                          // peer list response
	ENDPOINT_QUERY                     // reflexive endpoint discovery request
	ENDPOINT_REPLY                     // observed source endpoint
)

// String returns a human-readable name for the envelope type.
func (typ EnvelopeType) String() string {
	switch typ {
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
	case PEERS_ACK:
		return "PEERS_ACK"
	case ENDPOINT_QUERY:
		return "ENDPOINT_QUERY"
	case ENDPOINT_REPLY:
		return "ENDPOINT_REPLY"
	default:
		return "UNKNOWN"
	}
}

// Envelope wraps a message payload with its type and binary header metadata.
type Envelope struct {
	Type        EnvelopeType
	Payload     []byte
	Sender      string
	Recipient   string
	Timestamp   time.Time
	Seq         uint64
	Checksum    string
	SenderID    [16]byte
	RecipientID [16]byte
	Nonce       [12]byte
	Flags       uint8
}

// New creates a new Envelope of the given type with a zero timestamp,
// zero sequence number, empty sender, and empty payload.
func New(envelopeType EnvelopeType) *Envelope {
	return &Envelope{
		Type:      envelopeType,
		Payload:   []byte{},
		Timestamp: time.Now().UTC(),
	}
}
