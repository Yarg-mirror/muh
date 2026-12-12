package server

import (
	"encoding/json"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/store"
)

// PeerInfo is a live peer address with the identity reported by HELLO.
type PeerInfo struct {
	Address   string `json:"address"`
	Name      string `json:"name,omitempty"`
	ID        string `json:"id,omitempty"`
	Mode      string `json:"mode,omitempty"`
	PeerCount int    `json:"peer_count"`
	Latency   string `json:"latency,omitempty"`
}

// Event is a real-time UI event. It lives in the server package so the UDP
// server can publish without importing web; web aliases it.
type Event struct {
	ID   uint64
	Type string
	Data json.RawMessage
}

// EventSink accepts server events. Publish must never block.
type EventSink interface {
	Publish(Event)
}

type ackPayload struct {
	Checksum  string `json:"checksum"`
	Delivered bool   `json:"delivered"`
}

type peer struct {
	// addr is immutable after the peer is inserted into Server.peers;
	// *peer pointers may be used after unlocking s.mu on that basis.
	addr         *net.UDPAddr
	name         string
	mode         string
	pubKey       [32]byte
	hasPubKey    bool
	peerCount    int
	connected    bool
	lastActivity time.Time
	lastHello    time.Time
	helloRetries int
	pingJitter   time.Duration
	missed       int
	rtt          time.Duration
}

type Server struct {
	Port           int
	Conn           udpSocket
	peers          map[string]*peer
	store          Store
	contacts       ContactStore
	contactMu      sync.Mutex
	offerSentAt    map[string]time.Time
	refusedOffers  map[string]struct{}
	mu             sync.RWMutex
	retryMu        sync.Mutex
	retries        map[string]*retryEntry
	sinkMu         sync.RWMutex
	sink           EventSink
	stopCh         chan struct{}
	once           sync.Once
	pingOnce       sync.Once
	goodbyeOnce    sync.Once
	pingWG         sync.WaitGroup
	serveMu        sync.Mutex
	serveDone      chan struct{}
	closed         bool
	serving        bool
	name           string
	mode           string
	identity       *identity.Identity
	jitterMax      time.Duration
	advertised     atomic.Pointer[net.UDPAddr]
	endpointLocked atomic.Bool
	observedLogged atomic.Bool
	connectedCount int
}
type Store interface {
	Record(sender, recipient, message, checksum, sentAt string, raw []byte) (store.Message, bool, error)
	Deliver(checksum string) error
	Fail(checksum string) (bool, error)
	Pending(sender, recipient, address string) ([]store.Message, error)
}

// ContactStore is the contact persistence used by the offer exchange.
// It is optional: a nil contact store disables offers entirely.
type ContactStore interface {
	GetContact(id string) (store.Contact, bool, error)
	UpsertContact(contact store.Contact) (store.Contact, error)
	UpdateContact(contact store.Contact) (store.Contact, error)
	DeleteContact(id string) error
}

type pingTarget struct {
	key       string
	addr      *net.UDPAddr
	recipient string
	missed    int
}
