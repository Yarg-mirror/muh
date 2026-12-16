package mesh

import (
	"crypto/ed25519"
	"encoding/json"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

type PeerInfo struct {
	Address   string `json:"address"`
	Name      string `json:"name,omitempty"`
	ID        string `json:"id,omitempty"`
	Mode      string `json:"mode,omitempty"`
	PeerCount int    `json:"peer_count"`
	Latency   string `json:"latency,omitempty"`
	UserID    string `json:"user_id,omitempty"`
}

type Event struct {
	ID   uint64
	Type string
	Data json.RawMessage
}

type EventSink interface {
	Publish(Event)
}

type peer struct {
	// addr is immutable after the peer is inserted into Server.peers;
	// *peer pointers may be used after unlocking s.mu on that basis.
	addr         *net.UDPAddr
	name         string
	mode         NodeMode
	pubKey       ed25519.PublicKey // nil until learned from HELLO
	userPubKey   ed25519.PublicKey // nil until bound via USER_BINDING
	peerCount    int
	connected    bool
	lastActivity time.Time
	lastHello    time.Time
	helloRetries int
	pingJitter   time.Duration
	missed       int
	rtt          time.Duration
}

type serverLifecycle int

const (
	lifecycleNew serverLifecycle = iota
	lifecycleServing
	lifecycleClosed
)

type Server struct {
	Port  int
	Conn  udpSocket
	peers map[netip.AddrPort]*peer
	// directory maps a fingerprint to its peer key.
	directory map[identity.Fingerprint]netip.AddrPort
	// lanCandidates overrides dynamic collection when set (tests).
	lanCandidates  []netip.AddrPort
	dialPlans      map[netip.AddrPort]*dialPlan
	searches       map[identity.Fingerprint]*peerSearch
	hooks          Hooks
	mu             sync.RWMutex
	sinkMu         sync.RWMutex
	sink           EventSink
	stopCh         chan struct{}
	once           sync.Once
	pingOnce       sync.Once
	goodbyeOnce    sync.Once
	pingWG         sync.WaitGroup
	serveMu        sync.Mutex
	serveDone      chan struct{}
	lifecycle      serverLifecycle
	nameMu         sync.RWMutex
	name           string
	mode           NodeMode
	identity       *identity.Identity
	userMu         sync.RWMutex
	userIdentity   *identity.Identity
	jitterMax      time.Duration
	advertised     atomic.Pointer[advertisedEndpoint]
	observedLogged atomic.Bool
}

// Hooks are the mesh-to-messaging callbacks, installed once by the
// messaging service at startup. Nil hooks drop the corresponding work.
type Hooks struct {
	// OnPeerLearned runs once a HELLO handshake is accepted, before the
	// initial PING. Messaging replays pending messages and starts offer
	// work here instead of being called from finishHandshake.
	OnPeerLearned func(remote *net.UDPAddr, name, fingerprint string)
	// OnPeerLost runs when a connected peer is removed (GOODBYE or
	// liveness expiry). Messaging keeps its per-fingerprint state.
	OnPeerLost func(remote *net.UDPAddr)
	// OnTick runs on every liveness tick.
	OnTick func(now time.Time)
	// OnMessage receives MSG, MSG_ACK, CONTACT_OFFER and
	// CONTACT_OFFER_ACK envelopes with the verified sender admitted.
	OnMessage func(remote *net.UDPAddr, env *envelope.Envelope, data []byte, ctx DispatchContext)
	// OnReject runs when a known peer refuses an envelope. Messaging
	// fails its pending sends to that peer on RejectUnknownSender.
	OnReject func(remote *net.UDPAddr, reason uint8)
	// OnPeerBound runs when a valid USER_BINDING is accepted (new or rotation).
	// Messaging uses it to re-key pending send resolution and retry.
	OnPeerBound func(remote *net.UDPAddr, userFingerprint string)
}

// DispatchContext carries the human-readable names for one datagram:
// the learned sender label and this node's name. It is computed at
// dispatch entry and never serialized on the wire.
type DispatchContext struct {
	SenderName    string
	RecipientName string
}

// PeerSnapshot is an immutable copy of one known peer, safe to use
// after the mesh lock is released.
type PeerSnapshot struct {
	Addr   *net.UDPAddr
	Name   string
	Mode   NodeMode
	PubKey ed25519.PublicKey // nil until learned from HELLO
	UserID string            // fingerprint hex, empty = not linked
}

type pingTarget struct {
	key       netip.AddrPort
	addr      *net.UDPAddr
	recipient string
	missed    int
}
