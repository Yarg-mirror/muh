// Package server implements the UDP chat node: handshake, peers, liveness,
// messaging and endpoint discovery.
package server

import (
	"errors"
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
)

// Error variables
var (
	// ErrInvalidPeerAddress marks an address that cannot be used as a peer.
	ErrInvalidPeerAddress = errors.New("invalid peer address")
	// ErrPeerNotFound marks a valid address that is not a connected peer.
	ErrPeerNotFound = errors.New("peer not found")
	// ErrPeerLimitReached marks a node that already has maxPeers peers.
	ErrPeerLimitReached = errors.New("peer limit reached")
	// ErrMessageTooLarge marks a message exceeding the maximum payload size.
	ErrMessageTooLarge = errors.New("message too large")
)

// MaxMessageSize is the maximum serialized UDP envelope size. It keeps an
// IPv6 packet inside a 1300-byte MTU: 1252 + 40 + 8 = 1300.
const MaxMessageSize = envelope.BinaryMaxSize

// MaxNameSize is the maximum node-name size in bytes.
const MaxNameSize = envelope.MaxNameSize

const maxUDPPayload = 65535

// maxPeers is the maximum number of peers a single node may connect to.
// Stability: hard limit; changing requires protocol version bump.
const maxPeers = 200

// MaxPeers mirrors maxPeers for documentation and tests outside this package.
const MaxPeers = maxPeers

// helloCooldown limits automatic reconnect HELLOs triggered by REJECT.
const helloCooldown = time.Second

// pingCheckInterval is how often peer liveness is evaluated.
const pingCheckInterval = time.Second

// defaultPingInterval keeps liveness and pending cleanup running when
// StartPing is called without a positive interval.
const defaultPingInterval = 120 * time.Second

// endpointDiscoveryTimeout bounds the startup endpoint discovery exchange.
const endpointDiscoveryTimeout = 2 * time.Second

// maxIdleIntervals is the number of missed intervals before a peer is
// removed from the peer list.
// Stability: hard limit (3); 3 missed pings = removal.
const maxIdleIntervals = 3

// helloRetryInterval is how often a pending peer gets a new HELLO.
const helloRetryInterval = 2 * time.Second

// maxHelloRetries is the number of HELLO attempts before a pending peer
// is dropped.
const maxHelloRetries = 3

// defaultPingJitterMax spreads the first PING of a silence cycle so both
// peers do not race to ping each other at the same tick.
const defaultPingJitterMax = 5 * time.Second

// Node modes advertised in the HELLO payload.
const (
	ModeNode     = envelope.ModeNode
	ModeHeadless = envelope.ModeHeadless
)

// UI event types published by the server.
const (
	EventMessage       = "message"
	EventMessageAck    = "message_ack"
	EventMessageFailed = "message_failed"
	EventPeer          = "peer"
	EventPeers         = "peers"
	EventLog           = "log"
)

// invalidPeerIPRules lists IP classes that cannot be peer destinations.
// Rules see the resolved IP only: never hardcode IP:port here. The local
// endpoint is checked from the live listener, so -port changes are handled
// automatically. A future banlist should store IPs or CIDRs, not ports.
var invalidPeerIPRules = []struct {
	name   string
	reject func(net.IP) bool
}{
	{"unspecified", func(ip net.IP) bool { return ip.IsUnspecified() }},
	{"multicast", func(ip net.IP) bool { return ip.IsMulticast() }},
	{"broadcast", func(ip net.IP) bool { return ip.Equal(net.IPv4bcast) }},
}

// retryBase is the delay before the first retry. Subsequent retries
// double it: 2s, 4s, then 8s.
const retryBase = 2 * time.Second

// retryMaxAttempts is the number of retransmissions after the first send.
const retryMaxAttempts = 3
