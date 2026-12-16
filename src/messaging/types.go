// Package messaging implements user-to-user communication on top of the
// mesh package: message send/retry/store, mutual contact acceptation.
// It plugs into the mesh through mesh.Hooks.
package messaging

import (
	"encoding/hex"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

// Error variables for the contact exchange.
var (
	// ErrContactNotFound marks an unknown contact id in the contact store.
	ErrContactNotFound = errors.New("contact not found")
	// ErrContactStoreUnavailable marks a service without a contact store.
	ErrContactStoreUnavailable = errors.New("contact store unavailable")
	// ErrInvalidContactState marks a contact action refused by its state.
	ErrInvalidContactState = errors.New("invalid contact state")
	// ErrInvalidNickname marks a nickname refusing validation.
	ErrInvalidNickname = errors.New("invalid nickname")
	// ErrIdentityUnavailable marks a node without an identity.
	ErrIdentityUnavailable = errors.New("node identity unavailable")
	// ErrUserLocked marks an operation refused because the user identity
	// is locked (no passphrase entered yet).
	ErrUserLocked = errors.New("user identity locked")
)

// contactOfferResendInterval bounds outgoing offer resends on reconnect
// to one per fingerprint and interval.
const contactOfferResendInterval = time.Hour

// retryBase is the delay before the first retry. Subsequent retries
// double it: 2s, 4s, then 8s.
const retryBase = 2 * time.Second

// retryMaxAttempts is the number of retransmissions after the first send.
const retryMaxAttempts = 3

// Store is the message persistence used by the delivery exchange.
type Store interface {
	Record(sender, recipient, message, checksum, sentAt string, raw []byte) (store.Message, bool, error)
	RecordIncoming(incoming store.IncomingMessage) (store.Message, bool, error)
	CountLimbo(senderID string) (int, error)
	OutgoingSeqs(senderID string) (map[string]uint64, error)
	DeleteMessagesBySender(senderID string) error
	RevealLimbo(senderID string) error
	Deliver(checksum string) error
	Fail(checksum string) (bool, error)
	Pending(recipientID string) ([]store.Message, error)
	FailedOutgoingTo(recipientID string) ([]store.Message, error)
	Revive(checksum string) (bool, error)
}

// ContactStore is the contact persistence used by the offer exchange.
// It is optional: a nil contact store disables offers entirely.
type ContactStore interface {
	GetContact(id string) (store.Contact, bool, error)
	UpsertContact(contact store.Contact) (store.Contact, error)
	UpdateContact(contact store.Contact) (store.Contact, error)
	DeleteContact(id string) error
}

type ackPayload struct {
	Checksum string `json:"checksum"`
}

// OfferNonce is a contact-offer nonce in wire form, as carried by
// CONTACT_OFFER and CONTACT_OFFER_ACK payloads.
type OfferNonce [envelope.OfferNonceSize]byte

// Hex returns the stored hex form of the nonce.
func (nonce OfferNonce) Hex() string {
	return hex.EncodeToString(nonce[:])
}

// refusedOfferKey identifies a refused offer by contact and nonce.
type refusedOfferKey struct {
	contactID string
	nonce     OfferNonce
}

// wiringMode names how the service was wired at construction, from
// which stores were present. Guards read the mode, never raw nil
// fields; the per-site policies themselves are unchanged.
type wiringMode int

const (
	wiringFull wiringMode = iota
	wiringStoreOnly
	wiringStoreless
)

func wiringModeFor(messages Store, contacts ContactStore) wiringMode {
	if messages == nil {
		return wiringStoreless
	}
	if contacts == nil {
		return wiringStoreOnly
	}
	return wiringFull
}

func (s *Service) hasStore() bool {
	return s.mode != wiringStoreless
}

func (s *Service) hasContacts() bool {
	return s.mode == wiringFull
}

// Service drives messages and contacts over a mesh server.
type Service struct {
	mesh           *mesh.Server
	store          Store
	contacts       ContactStore
	mode           wiringMode
	contactMu      sync.Mutex
	offerSentAt    map[string]time.Time
	refusedOffers  map[refusedOfferKey]struct{}
	retryMu        sync.Mutex
	retries        map[string]*retryEntry
	seqMu          sync.Mutex
	seqs           map[string]uint64
	userMu         sync.Mutex
	userIdentity   *identity.Identity
	lockedMode     bool
	unlockAttempts int
	lastAttempt    time.Time
	identityStore  IdentityStore
}

// New builds the messaging service on meshSrv and installs its hooks.
// Either store may be nil: a store-less service (headless wiring)
// stores nothing, refuses every incoming MSG with REJECT
// unknown_sender, and refuses local emission. A message store without
// a contact store (partial wiring, tests only) disables the contact
// gate on emission and admission, mirroring the pre-split behavior.
func New(meshSrv *mesh.Server, messages Store, contacts ContactStore) *Service {
	service := newServiceStruct(meshSrv, messages, contacts)
	if idStore, ok := messages.(IdentityStore); ok {
		service.identityStore = idStore
	}
	service.seedSeqs(messages, meshSrv.OwnFingerprint())
	service.installMeshHooks(meshSrv)
	return service
}

// newServiceStruct initialise les champs et maps d'un Service.
func newServiceStruct(meshSrv *mesh.Server, messages Store, contacts ContactStore) *Service {
	return &Service{
		mesh:          meshSrv,
		store:         messages,
		contacts:      contacts,
		mode:          wiringModeFor(messages, contacts),
		offerSentAt:   make(map[string]time.Time),
		refusedOffers: make(map[refusedOfferKey]struct{}),
		retries:       make(map[string]*retryEntry),
		seqs:          make(map[string]uint64),
	}
}

// installMeshHooks branche les callbacks du mesh vers ce service.
func (s *Service) installMeshHooks(meshSrv *mesh.Server) {
	meshSrv.SetHooks(mesh.Hooks{
		OnPeerLearned: s.peerLearned,
		OnTick:        s.retryDue,
		OnMessage:     s.dispatch,
		OnReject:      s.peerRejected,
		OnPeerBound:   s.peerBound,
	})
}

// dispatch routes a messaging envelope delivered by the mesh.
func (s *Service) dispatch(remote *net.UDPAddr, env *envelope.Envelope, data []byte, ctx mesh.DispatchContext) {
	switch env.Type {
	case envelope.MSG:
		s.handleMsg(remote, env, data, ctx)
	case envelope.MSG_ACK:
		s.handleMsgAck(env)
	case envelope.CONTACT_OFFER:
		s.handleContactOffer(remote, env)
	case envelope.CONTACT_OFFER_ACK:
		s.handleContactOfferAck(remote, env)
	case envelope.CHANGENAME:
		s.handleChangeName(remote, env)
	case envelope.CHANGENAME_ACK:
		s.handleChangeNameAck(remote, env)
	}
}

// seedSeqs restores per-recipient emission counters from stored
// outgoing rows, so seq stays monotonic across restarts. A nil
// store or identity-less node starts every counter at zero.
func (s *Service) seedSeqs(messages Store, ownFingerprint string) {
	if messages == nil || ownFingerprint == "" {
		return
	}
	seqs, err := messages.OutgoingSeqs(ownFingerprint)
	if err != nil {
		log.Error("seed emission seq counters failed", "error", err)
		return
	}
	s.seqs = seqs
}

// nextSeq returns the next emission sequence for a recipient fingerprint.
func (s *Service) nextSeq(recipientKey string) uint64 {
	s.seqMu.Lock()
	defer s.seqMu.Unlock()
	if s.seqs == nil {
		s.seqs = make(map[string]uint64)
	}
	s.seqs[recipientKey]++
	return s.seqs[recipientKey]
}

// peerLearned replays pending messages for a freshly verified peer and
// starts any pending contact offer. PeerLost is intentionally not wired:
// per-fingerprint state survives an endpoint change.
func (s *Service) peerLearned(remote *net.UDPAddr, name, fingerprint string) {
	s.persistLearnedName(remote, name, fingerprint)
	s.resendPending(remote, name, fingerprint)
	s.maybeOfferContact(remote)
}

// persistLearnedName stores the name announced in a HELLO or
// HELLO_ACK on the matching contact, so the label survives the
// peer disconnecting and renames propagate at the next handshake.
// Empty names and the address fallback carry no announcement.
func (s *Service) persistLearnedName(remote *net.UDPAddr, name, fingerprint string) {
	if s.contacts == nil || name == "" || name == remote.String() {
		return
	}
	fingerprint = s.resolveLearnedContactID(remote, fingerprint)
	if fingerprint == "" {
		return
	}
	contact, found, err := s.contacts.GetContact(fingerprint)
	if err != nil {
		log.Error("load contact for learned name failed",
			"id", fingerprint, "error", err)
		return
	}
	if !found || contact.Name == name {
		return
	}
	s.writeLearnedName(fingerprint, contact, name)
}

// writeLearnedName met à jour le nom du contact appris par HELLO.
func (s *Service) writeLearnedName(fingerprint string, contact store.Contact, name string) {
	contact.Name = name
	if _, err := s.contacts.UpdateContact(contact); err != nil {
		log.Error("persist learned contact name failed",
			"id", fingerprint, "error", err)
	}
}

// resolveLearnedContactID maps the transport fingerprint handed by the
// mesh hook to the contact key: the bound user fingerprint (UserID) when
// the peer at remote is bound, else the transport fingerprint (unbound
// peers keep the legacy keying). Lookup is by PeerInfo.Address.
func (s *Service) resolveLearnedContactID(remote *net.UDPAddr, transportFP string) string {
	address := remote.String()
	for _, peer := range s.mesh.PeerInfos() {
		if peer.Address != address {
			continue
		}
		if peer.UserID != "" {
			return peer.UserID
		}
		return transportFP
	}
	return transportFP
}
