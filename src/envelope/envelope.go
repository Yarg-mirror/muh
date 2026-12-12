// Package envelope defines the binary UDP envelope format and its
// payload codecs.
package envelope

import (
	"fmt"
	"math"
	"time"
)

// EnvelopeType identifies the purpose of a message.
type EnvelopeType int

// Stability: iota order is the wire protocol. Never reorder.
const (
	HELLO             EnvelopeType = iota // discovery handshake
	PING                                  // liveness check
	PONG                                  // liveness response
	MSG                                   // chat payload
	MSG_ACK                               // delivery acknowledgement
	PEERS                                 // peer list exchange
	HELLO_ACK                             // handshake response
	REJECT                                // rejected unknown peer or envelope
	PEERS_ACK                             // peer list response
	ENDPOINT_QUERY                        // reflexive endpoint discovery request
	ENDPOINT_REPLY                        // observed source endpoint
	GOODBYE                               // graceful shutdown notification
	CONTACT_OFFER                         // mutual-acceptation offer (nonce, pubkey, name)
	CONTACT_OFFER_ACK                     // mutual-acceptation acknowledgement (nonce, pubkey)
)

var envelopeTypeNames = [...]string{
	HELLO:             "HELLO",
	PING:              "PING",
	PONG:              "PONG",
	MSG:               "MSG",
	MSG_ACK:           "MSG_ACK",
	PEERS:             "PEERS",
	HELLO_ACK:         "HELLO_ACK",
	REJECT:            "REJECT",
	PEERS_ACK:         "PEERS_ACK",
	ENDPOINT_QUERY:    "ENDPOINT_QUERY",
	ENDPOINT_REPLY:    "ENDPOINT_REPLY",
	GOODBYE:           "GOODBYE",
	CONTACT_OFFER:     "CONTACT_OFFER",
	CONTACT_OFFER_ACK: "CONTACT_OFFER_ACK",
}

// String returns a human-readable name for the envelope type.
func (typ EnvelopeType) String() string {
	if typ < HELLO || typ > CONTACT_OFFER_ACK {
		return "UNKNOWN"
	}
	return envelopeTypeNames[typ]
}

// FlagsSigned marque une enveloppe signée : les 64 derniers octets sont la
// signature Ed25519 des octets précédents (header + payload), hors trailer.
const FlagsSigned uint8 = 1

// Signed rapporte si l'enveloppe porte le trailer de signature.
func (e *Envelope) Signed() bool {
	return e.Flags&FlagsSigned != 0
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
	// Signature est le trailer de 64 octets quand FlagsSigned est positionné,
	// vide sinon ; rempli par UnmarshalBinary, jamais par MarshalBinary.
	Signature []byte
}

// New creates a new Envelope of the given type with the current UTC
// timestamp, zero sequence number, empty sender, and empty payload.
func New(envelopeType EnvelopeType) *Envelope {
	return &Envelope{
		Type:      envelopeType,
		Payload:   []byte{},
		Timestamp: time.Now().UTC(),
	}
}

// peerCountToU16 bounds a peer count to the uint16 wire field range.
func peerCountToU16(peerCount int) (uint16, error) {
	if peerCount < 0 || peerCount > math.MaxUint16 {
		return 0, fmt.Errorf("peer count %d out of uint16 range", peerCount)
	}
	return uint16(peerCount), nil
}
