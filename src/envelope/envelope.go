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
	GOODBYE                               // graceful shutdown notification
	CONTACT_OFFER                         // mutual-acceptation offer
	CONTACT_OFFER_ACK                     // mutual-acceptation ack
	SEARCH_PEER                           // fingerprint lookup request
	SEARCH_PEER_ACK                       // fingerprint lookup response
	PEERS_LAN                             // peer list with LAN candidates
	CHANGENAME                            // node rename notification
	CHANGENAME_ACK                        // rename acknowledgement
	USER_BINDING                          // identité utilisateur liée au transport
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
	GOODBYE:           "GOODBYE",
	CONTACT_OFFER:     "CONTACT_OFFER",
	CONTACT_OFFER_ACK: "CONTACT_OFFER_ACK",
	SEARCH_PEER:       "SEARCH_PEER",
	SEARCH_PEER_ACK:   "SEARCH_PEER_ACK",
	PEERS_LAN:         "PEERS_LAN",
	CHANGENAME:        "CHANGENAME",
	CHANGENAME_ACK:    "CHANGENAME_ACK",
	USER_BINDING:      "USER_BINDING",
}

// String returns a human-readable name for the envelope type.
func (typ EnvelopeType) String() string {
	if typ < HELLO || typ > USER_BINDING {
		return "UNKNOWN"
	}
	return envelopeTypeNames[typ]
}

// FlagsSigned marque une enveloppe signée : les 64 derniers octets sont la
// signature Ed25519 des octets précédents (header + payload), hors trailer.
const FlagsSigned uint8 = 1

// Signed rapporte si l'enveloppe porte le trailer de signature.
func (e *Envelope) Signed() bool {
	return e.Flags&FlagsSigned != 0 && e.Signature != nil
}

// Envelope wraps a message payload with its type and binary header metadata.
type Envelope struct {
	Type        EnvelopeType
	Payload     []byte
	Timestamp   time.Time
	Seq         uint64
	Checksum    Checksum
	SenderID    [16]byte
	RecipientID [16]byte
	Nonce       [12]byte
	Flags       uint8
	// Signature est le trailer quand FlagsSigned est positionné, nil
	// sinon ; rempli par UnmarshalBinary, jamais par MarshalBinary.
	Signature *Signature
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
