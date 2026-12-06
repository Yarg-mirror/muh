package server

import (
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"sort"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/store"
)

var (
	// ErrInvalidPeerAddress marks an address that cannot be used as a peer.
	ErrInvalidPeerAddress = errors.New("invalid peer address")
	// ErrPeerNotFound marks a valid address that is not a connected peer.
	ErrPeerNotFound = errors.New("peer not found")
	// ErrPeerLimitReached marks a node that already has maxPeers peers.
	ErrPeerLimitReached = errors.New("peer limit reached")
)

// MaxMessageSize is the maximum serialized UDP envelope size. It keeps an
// IPv6 packet inside a 1300-byte MTU: 1252 + 40 + 8 = 1300.
const MaxMessageSize = 1252

// MaxNameSize is the maximum node-name size in bytes.
const MaxNameSize = envelope.MaxNameSize

const maxUDPPayload = 65535

// ValidateName checks the local or advertised node name.
func ValidateName(name string) error {
	if name == "" {
		return fmt.Errorf("name must not be empty")
	}
	if len(name) > MaxNameSize {
		return fmt.Errorf("name exceeds %d bytes", MaxNameSize)
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("name must be valid UTF-8")
	}
	return nil
}

// maxPeers is the maximum number of peers a single node may connect to.
const maxPeers = 200

// helloCooldown limits automatic reconnect HELLOs triggered by REJECT.
const helloCooldown = time.Second

const (
	// PingCheckInterval is how often peer liveness is evaluated.
	PingCheckInterval = time.Second
	// defaultPingInterval keeps liveness and pending cleanup running when
	// StartPing is called without a positive interval.
	defaultPingInterval = 120 * time.Second
	// endpointDiscoveryTimeout bounds the startup endpoint discovery exchange.
	endpointDiscoveryTimeout = 2 * time.Second
	// maxIdleIntervals is the number of missed intervals before a peer is
	// removed from the peer list.
	maxIdleIntervals = 3
	// helloRetryInterval is how often a pending peer gets a new HELLO.
	helloRetryInterval = 2 * time.Second
	// maxHelloRetries is the number of HELLO attempts before a pending peer
	// is dropped.
	maxHelloRetries = 3
	// defaultPingJitterMax spreads the first PING of a silence cycle so both
	// peers do not race to ping each other at the same tick.
	defaultPingJitterMax = 5 * time.Second
)

// Node modes advertised in the HELLO payload.
const (
	ModeNode     = "node"
	ModeHeadless = "headless"
)

// PeerInfo is a live peer address with the identity reported by HELLO.
type PeerInfo struct {
	Address   string `json:"address"`
	Name      string `json:"name,omitempty"`
	Mode      string `json:"mode,omitempty"`
	PeerCount int    `json:"peer_count"`
	Latency   string `json:"latency,omitempty"`
}

// UI event types published by the server.
const (
	EventMessage    = "message"
	EventMessageAck = "message_ack"
	EventPeer       = "peer"
	EventPeers      = "peers"
	EventLog        = "log"
)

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
	addr         *net.UDPAddr
	name         string
	mode         string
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
	Port       int
	Conn       *net.UDPConn
	peers      map[string]*peer
	recorder   Recorder
	mu         sync.RWMutex
	sinkMu     sync.RWMutex
	sink       EventSink
	stopCh     chan struct{}
	once       sync.Once
	name       string
	mode       string
	jitterMax  time.Duration
	advertised *net.UDPAddr
}

type Recorder interface {
	Record(sender, recipient, message, checksum, sentAt string, raw []byte) (store.Message, bool, error)
	Deliver(checksum string) error
}

// PendingRecorder lists undelivered outgoing messages for a peer.
type PendingRecorder interface {
	Pending(sender, recipient, address string) ([]store.Message, error)
}

func New(port int, recorder Recorder, name, mode string) (*Server, error) {
	if mode != ModeHeadless {
		mode = ModeNode
	}
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		log.Error("failed to listen on UDP port", "port", port, "error", err)
		return nil, fmt.Errorf("listen on udp:%d: %w", port, err)
	}
	s := &Server{
		Port:      port,
		Conn:      conn,
		peers:     make(map[string]*peer),
		recorder:  recorder,
		stopCh:    make(chan struct{}),
		name:      name,
		mode:      mode,
		jitterMax: defaultPingJitterMax,
	}
	log.Info("UDP server created", "port", port, "name", name, "mode", mode)
	return s, nil
}

// SetEventSink installs the real-time event consumer. It may be called before
// Serve; events published without a sink are dropped.
func (s *Server) SetEventSink(sink EventSink) {
	s.sinkMu.Lock()
	s.sink = sink
	s.sinkMu.Unlock()
}

func (s *Server) eventSink() EventSink {
	s.sinkMu.RLock()
	defer s.sinkMu.RUnlock()
	return s.sink
}

// publish marshals payload and emits it. Publish never blocks on the sink, and
// no peer lock is held by callers.
func (s *Server) publish(kind string, payload any) {
	sink := s.eventSink()
	if sink == nil {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		log.Error("failed to marshal UI event", "type", kind, "error", err)
		return
	}
	sink.Publish(Event{Type: kind, Data: data})
}

func (s *Server) Serve() {
	log.Info("UDP server listen loop started", "port", s.Port)
	buf := make([]byte, maxUDPPayload)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			log.Error("UDP read error", "port", s.Port, "error", err)
			continue
		}
		if n > MaxMessageSize {
			log.Warn("datagram exceeds max size", "remote", remote.String(),
				"bytes", n, "max", MaxMessageSize)
			continue
		}

		env, err := decodeEnvelope(buf[:n])
		if err != nil {
			log.Warn("invalid binary envelope, dropping message",
				"remote", remote.String(), "error", err)
			continue
		}

		if err := env.ValidateBinary(); err != nil {
			log.Warn("invalid binary envelope checksum, dropping message",
				"remote", remote.String(), "error", err)
			continue
		}
		switch env.Type {
		case envelope.ENDPOINT_QUERY:
			s.handleEndpointQuery(remote, env)
			continue
		case envelope.ENDPOINT_REPLY:
			log.Debug("unsolicited endpoint reply", "remote", remote.String())
			continue
		}
		env.Sender = s.peerLabel(remote.String())
		env.Recipient = s.name
		if env.SenderID != envelope.Fingerprint(remote.String()) {
			log.Warn("sender fingerprint mismatch, dropping message",
				"remote", remote.String())
			continue
		}
		localID := s.endpointID(remote)
		if env.RecipientID != ([16]byte{}) && env.RecipientID != localID {
			log.Warn("recipient fingerprint mismatch, dropping message",
				"remote", remote.String())
			continue
		}

		allowPending := env.Type == envelope.HELLO ||
			env.Type == envelope.HELLO_ACK || env.Type == envelope.REJECT
		known, accepted := s.touchPeer(remote, allowPending)
		if known && !accepted {
			log.Debug("dropped envelope from pending peer",
				"remote", remote.String(), "type", env.Type.String())
			continue
		}
		if !known && env.Type != envelope.HELLO {
			if env.Type != envelope.REJECT {
				log.Warn("rejected envelope from unknown peer",
					"remote", remote.String(), "type", env.Type.String())
				s.sendReject(remote, envelope.RejectUnknownPeer)
			} else {
				log.Warn("dropped REJECT from unknown peer", "remote", remote.String())
			}
			continue
		}

		log.Debug("message received", "remote", remote.String(), "type", env.Type.String(), "seq", env.Seq)
		switch env.Type {
		case envelope.HELLO:
			s.handleHello(remote, env)
		case envelope.HELLO_ACK:
			s.handleHelloAck(remote, env)
		case envelope.PING:
			log.Debug("PING received", "remote", remote.String())
			payload, err := envelope.EncodePong(env.Timestamp,
				s.advertisedPeerCount(remote))
			if err != nil {
				log.Error("failed to encode PONG payload",
					"remote", remote.String(), "error", err)
				break
			}
			pong := envelope.New(envelope.PONG)
			pong.Payload = payload
			if err := s.send(remote, pong); err != nil {
				log.Error("failed to respond PONG", "remote", remote.String(), "error", err)
			}
		case envelope.PONG:
			t, peerCount, err := envelope.DecodePong(env.Payload)
			if err != nil {
				log.Warn("invalid PONG payload, ignored",
					"remote", remote.String(), "error", err)
				break
			}
			peerCount = clampPeerCount(peerCount)
			rtt := time.Since(t)
			var changed PeerInfo
			s.mu.Lock()
			p, ok := s.peers[remote.String()]
			if ok {
				p.rtt = rtt
				p.peerCount = peerCount
				changed = PeerInfo{
					Address:   remote.String(),
					Name:      p.name,
					Mode:      p.mode,
					PeerCount: p.peerCount,
					Latency:   formatDuration(p.rtt),
				}
			}
			s.mu.Unlock()
			if changed.Address != "" {
				s.publish(EventPeer, changed)
			}
			log.Debug("RTT measured", "remote", remote.String(),
				"rtt", formatDuration(rtt), "peers", peerCount)
			// Share our list only with peers that have strictly fewer
			// peers than us.
			if ok && peerCount < maxPeers &&
				peerCount < s.advertisedPeerCount(remote) {
				if err := s.sendPeers(remote, false); err != nil {
					log.Error("failed to send PEERS",
						"remote", remote.String(), "error", err)
				}
			}
		case envelope.MSG:
			if env.Payload != nil && env.Sender != "" {
				recipient := env.Recipient
				if recipient == "" {
					recipient = s.name
				}
				raw := append([]byte(nil), buf[:n]...)
				s.recordIfChat(env.Sender, recipient, string(env.Payload),
					env.Checksum, env.Timestamp.Format(time.RFC3339Nano), raw)
				ackData, err := envelope.EncodeAck(env.Checksum)
				if err != nil {
					log.Error("failed to encode MSG_ACK payload",
						"remote", remote.String(), "error", err)
					break
				}
				ackEnv := envelope.New(envelope.MSG_ACK)
				ackEnv.Recipient = env.Sender
				ackEnv.Payload = ackData
				if err := s.send(remote, ackEnv); err != nil {
					log.Error("failed to send MSG_ACK", "remote", remote.String(), "error", err)
				} else {
					log.Info("MSG_ACK sent", "remote", remote.String(), "checksum", env.Checksum)
					s.markDelivered(env.Checksum)
				}
			}
		case envelope.MSG_ACK:
			checksum, err := envelope.DecodeAck(env.Payload)
			if err != nil {
				log.Warn("invalid MSG_ACK payload",
					"remote", remote.String(), "error", err)
				break
			}
			s.markDelivered(checksum)
		case envelope.PEERS:
			s.handlePeerList(remote, env, false)
		case envelope.PEERS_ACK:
			s.handlePeerList(remote, env, true)
		case envelope.REJECT:
			reason, err := envelope.DecodeReject(env.Payload)
			if err != nil {
				log.Warn("invalid REJECT payload",
					"remote", remote.String(), "error", err)
				break
			}
			reasonName := envelope.RejectReasonName(reason)
			log.Debug("REJECT received", "remote", remote.String(),
				"reason", reasonName)
			s.handleReject(remote, reasonName)
		default:
			log.Warn("unknown envelope type", "type", env.Type.String(), "remote", remote.String())
		}
	}
}

func (s *Server) handleHello(remote *net.UDPAddr, env *envelope.Envelope) {
	name, mode, peerCount, accepted := s.learnFromHello(remote, env)
	log.Debug("HELLO received", "remote", remote.String(), "name", name,
		"mode", mode, "peers", peerCount)
	if !accepted {
		if s.peerSlotsFull() {
			log.Info("HELLO rejected, peer list full",
				"remote", remote.String(), "name", name, "mode", mode)
			s.sendReject(remote, envelope.RejectFull)
		} else {
			log.Warn("HELLO rejected", "remote", remote.String(),
				"name", name, "mode", mode)
		}
		return
	}
	if err := s.sendHello(remote, envelope.HELLO_ACK); err != nil {
		log.Error("failed to respond HELLO_ACK", "remote", remote.String(), "error", err)
	}
	s.resendPending(remote, name)

	// Envoi d'un PING initial pour mesurer le RTT de ce pair.
	if err := s.sendPing(remote); err != nil {
		log.Error("failed to send initial PING", "remote", remote.String(), "error", err)
	}
}

func (s *Server) handleHelloAck(remote *net.UDPAddr, env *envelope.Envelope) {
	name, mode, peerCount, accepted := s.learnFromHello(remote, env)
	log.Debug("HELLO_ACK received", "remote", remote.String(),
		"name", name, "mode", mode, "peers", peerCount)
	if !accepted {
		return
	}
	s.resendPending(remote, name)
}

// resendPending replays undelivered outgoing messages after a handshake.
func (s *Server) resendPending(remote *net.UDPAddr, name string) {
	lister, ok := s.recorder.(PendingRecorder)
	if !ok {
		return
	}
	recipient := name
	if recipient == "" {
		recipient = remote.String()
	}
	pending, err := lister.Pending(s.name, recipient, remote.String())
	if err != nil {
		log.Error("failed to list pending messages", "remote", remote.String(),
			"error", err)
		return
	}
	for _, msg := range pending {
		if len(msg.RawEnvelope) == 0 {
			log.Warn("cannot resend message without raw envelope",
				"remote", remote.String(), "checksum", msg.Checksum)
			continue
		}
		env, err := decodeEnvelope(msg.RawEnvelope)
		if err != nil {
			log.Warn("cannot parse pending envelope", "remote", remote.String(),
				"checksum", msg.Checksum, "error", err)
			continue
		}
		if env.Type != envelope.MSG || env.Checksum != msg.Checksum {
			log.Warn("pending envelope does not match stored message",
				"remote", remote.String(), "checksum", msg.Checksum)
			continue
		}
		if err := env.ValidateBinary(); err != nil {
			log.Warn("pending binary checksum is invalid",
				"remote", remote.String(), "checksum", msg.Checksum, "error", err)
			continue
		}
		if len(msg.RawEnvelope) > MaxMessageSize {
			log.Warn("pending envelope exceeds max size",
				"remote", remote.String(), "checksum", msg.Checksum,
				"bytes", len(msg.RawEnvelope), "max", MaxMessageSize)
			continue
		}
		if _, err := s.Conn.WriteToUDP(msg.RawEnvelope, remote); err != nil {
			log.Error("failed to resend pending message", "remote", remote.String(),
				"checksum", msg.Checksum, "error", err)
			continue
		}
		log.Info("pending message resent", "remote", remote.String(),
			"checksum", msg.Checksum)
	}
}

// handleReject re-announces this node after a known peer rejected it. The
// cooldown avoids a HELLO burst when several messages are rejected together.
func (s *Server) handleReject(remote *net.UDPAddr, reason string) {
	if reason == envelope.RejectReasonName(envelope.RejectFull) {
		s.dropPeer(remote, reason)
		return
	}
	now := time.Now()
	s.mu.Lock()
	var p *peer
	for _, candidate := range s.peers {
		if candidate.addr.IP.Equal(remote.IP) && candidate.addr.Port == remote.Port {
			p = candidate
			break
		}
	}
	if p == nil {
		s.mu.Unlock()
		log.Debug("REJECT from unknown peer ignored", "remote", remote.String())
		return
	}
	if !p.lastHello.IsZero() && now.Sub(p.lastHello) < helloCooldown {
		s.mu.Unlock()
		log.Debug("reconnect HELLO throttled", "remote", remote.String(),
			"reason", reason)
		return
	}
	p.lastHello = now
	s.mu.Unlock()

	log.Info("REJECT received, reconnecting with HELLO",
		"remote", remote.String(), "reason", reason)
	if err := s.sendHello(remote, envelope.HELLO); err != nil {
		log.Error("failed to send reconnect HELLO",
			"remote", remote.String(), "error", err)
	}
}

func (s *Server) learnFromHello(remote *net.UDPAddr, env *envelope.Envelope) (string, string, int, bool) {
	name := env.Sender
	helloMode, helloName, peerCount, err := envelope.DecodeHello(env.Payload)
	if err != nil {
		log.Warn("invalid HELLO payload", "remote", remote.String(), "error", err)
		return name, "", 0, false
	}
	if helloName != "" {
		name = helloName
	}
	accepted := s.learnPeer(remote, name, helloMode, peerCount)
	return name, helloMode, peerCount, accepted
}

// advertisedPeerCount reports how many peers this node has for a HELLO or
// HELLO_ACK sent to remote. A target that is still waiting for its handshake
// counts as one peer, so the advertised number matches the result of the
// exchange.
func (s *Server) advertisedPeerCount(remote *net.UDPAddr) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	count := 0
	targetConnected := false
	for _, p := range s.peers {
		if p.connected {
			count++
			if p.addr.IP.Equal(remote.IP) && p.addr.Port == remote.Port {
				targetConnected = true
			}
		}
	}
	if !targetConnected {
		count++
	}
	return count
}

func (s *Server) sendHello(remote *net.UDPAddr, typ envelope.EnvelopeType) error {
	payload, err := envelope.EncodeHello(s.mode, s.name, s.advertisedPeerCount(remote))
	if err != nil {
		return fmt.Errorf("encode HELLO payload: %w", err)
	}
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
}

// learnPeer records the identity of a known peer, or adds a peer discovered
// through HELLO when the peer limit allows it.
// clampPeerCount bounds a peer count advertised by the network.
func clampPeerCount(count int) int {
	if count < 0 {
		return 0
	}
	if count > maxPeers {
		return maxPeers
	}
	return count
}

// setPeerCount stores the peer count advertised by remote and publishes the
// change when it differs.
func (s *Server) setPeerCount(remote *net.UDPAddr, count int) {
	count = clampPeerCount(count)
	var changed PeerInfo
	s.mu.Lock()
	if p, ok := s.peers[remote.String()]; ok && p.peerCount != count {
		p.peerCount = count
		changed = PeerInfo{
			Address:   remote.String(),
			Name:      p.name,
			Mode:      p.mode,
			PeerCount: count,
			Latency:   formatDuration(p.rtt),
		}
	}
	s.mu.Unlock()
	if changed.Address != "" {
		s.publish(EventPeer, changed)
	}
}

// hasPeer reports whether addr is already known, pending or connected.
func (s *Server) hasPeer(addr *net.UDPAddr) bool {
	key := addr.String()
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.peers[key]; ok {
		return true
	}
	for _, p := range s.peers {
		if p.addr.IP.Equal(addr.IP) && p.addr.Port == addr.Port {
			return true
		}
	}
	return false
}

func (s *Server) peerSlotsFull() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.peers) >= maxPeers
}

// sharedPeers returns connected peers, excluding remote, sorted by advertised
// peer count (descending for PEERS, ascending for PEERS_ACK).
func (s *Server) sharedPeers(remote *net.UDPAddr, ascending bool) []*net.UDPAddr {
	type entry struct {
		addr  *net.UDPAddr
		count int
	}
	s.mu.RLock()
	list := make([]entry, 0, len(s.peers))
	for _, p := range s.peers {
		if !p.connected {
			continue
		}
		if p.addr.IP.Equal(remote.IP) && p.addr.Port == remote.Port {
			continue
		}
		list = append(list, entry{addr: p.addr, count: p.peerCount})
	}
	s.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			if ascending {
				return list[i].count < list[j].count
			}
			return list[i].count > list[j].count
		}
		return list[i].addr.String() < list[j].addr.String()
	})
	if len(list) > envelope.MaxSharedPeers {
		list = list[:envelope.MaxSharedPeers]
	}
	addrs := make([]*net.UDPAddr, len(list))
	for i := range list {
		addrs[i] = list[i].addr
	}
	return addrs
}

func (s *Server) sendPeers(remote *net.UDPAddr, ack bool) error {
	payload, err := envelope.EncodePeerList(
		s.advertisedPeerCount(remote), s.sharedPeers(remote, ack))
	if err != nil {
		return fmt.Errorf("encode peer list: %w", err)
	}
	typ := envelope.PEERS
	if ack {
		typ = envelope.PEERS_ACK
	}
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
}

// handlePeerList learns addresses from PEERS or PEERS_ACK, HELLOs the new
// ones, and answers PEERS with PEERS_ACK unless the sender is full.
func (s *Server) handlePeerList(remote *net.UDPAddr, env *envelope.Envelope, ack bool) {
	total, addrs, err := envelope.DecodePeerList(env.Payload)
	if err != nil {
		log.Warn("invalid peer list payload", "remote", remote.String(),
			"type", env.Type.String(), "error", err)
		return
	}
	s.setPeerCount(remote, total)

	self := s.localAddressFor(remote)
	seen := make(map[string]struct{}, len(addrs))
	added := 0
	for _, addr := range addrs {
		key := addr.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if addr.IP.Equal(self.IP) && addr.Port == self.Port {
			continue
		}
		if s.hasPeer(addr) {
			continue
		}
		if s.peerSlotsFull() {
			break
		}
		if err := s.connect(key, true); err != nil {
			log.Debug("gossip connect failed", "remote", remote.String(),
				"peer", key, "error", err)
			continue
		}
		added++
	}
	log.Debug("peer list received", "remote", remote.String(),
		"type", env.Type.String(), "peers", total, "listed", len(addrs),
		"added", added)
	if ack || total >= maxPeers {
		return
	}
	if err := s.sendPeers(remote, true); err != nil {
		log.Error("failed to send PEERS_ACK", "remote", remote.String(),
			"error", err)
	}
}

func (s *Server) learnPeer(addr *net.UDPAddr, name, mode string, peerCount int) bool {
	peerCount = clampPeerCount(peerCount)
	if name == "" && mode == "" {
		return false
	}
	if name != "" {
		if err := ValidateName(name); err != nil {
			log.Warn("invalid peer name", "remote", addr.String(), "error", err)
			return false
		}
	}

	s.mu.Lock()
	now := time.Now()
	var key string
	found := false
	added := false
	var changed PeerInfo
	for k, p := range s.peers {
		if p.addr.IP.Equal(addr.IP) && p.addr.Port == addr.Port {
			oldName, oldMode, oldCount := p.name, p.mode, p.peerCount
			wasConnected := p.connected
			if name != "" {
				p.name = name
			}
			if mode != "" {
				p.mode = mode
			}
			p.peerCount = peerCount
			p.connected = true
			p.helloRetries = 0
			p.lastActivity = now
			p.missed = 0
			p.pingJitter = s.newPingJitter()
			key, found = k, true
			if oldName != p.name || oldMode != p.mode ||
				oldCount != p.peerCount || !wasConnected {
				changed = PeerInfo{
					Address:   key,
					Name:      p.name,
					Mode:      p.mode,
					PeerCount: p.peerCount,
				}
			}
			break
		}
	}
	if !found && name != "" && len(s.peers) < maxPeers {
		copied := &net.UDPAddr{
			IP:   append(net.IP(nil), addr.IP...),
			Port: addr.Port,
			Zone: addr.Zone,
		}
		s.peers[addr.String()] = &peer{
			addr:         copied,
			name:         name,
			mode:         mode,
			peerCount:    peerCount,
			connected:    true,
			lastActivity: now,
			pingJitter:   s.newPingJitter(),
		}
		key, found, added = addr.String(), true, true
		changed = PeerInfo{
			Address:   key,
			Name:      name,
			Mode:      mode,
			PeerCount: peerCount,
		}
	}
	s.mu.Unlock()

	switch {
	case added:
		log.Info("peer discovered by HELLO", "peer", key, "name", name,
			"mode", mode, "peers", peerCount)
	case found:
		log.Debug("peer identified", "peer", key, "name", name,
			"mode", mode, "peers", peerCount)
	default:
		log.Warn("HELLO from unknown peer ignored: peer limit reached",
			"remote", addr.String(), "name", name, "mode", mode,
			"peers", peerCount)
	}
	if found && (added || changed.Address != "") {
		s.publish(EventPeer, changed)
	}
	return found
}

// dropPeer removes a peer and publishes the remaining list when it was
// connected. Pending peers are invisible and only stop being retried.
func (s *Server) dropPeer(remote *net.UDPAddr, reason string) {
	s.mu.Lock()
	key := ""
	connected := false
	for k, p := range s.peers {
		if p.addr.IP.Equal(remote.IP) && p.addr.Port == remote.Port {
			key, connected = k, p.connected
			delete(s.peers, k)
			break
		}
	}
	s.mu.Unlock()
	if key == "" {
		return
	}
	log.Info("peer dropped", "peer", key, "reason", reason)
	if connected {
		s.publish(EventPeers, s.PeerInfos())
	}
}

// SendMsg sends a message to a known peer, pending or connected. A message
// sent to a pending peer is stored and replayed after its handshake.
func (s *Server) SendMsg(server string, msg string) error {
	if msg == "" {
		return fmt.Errorf("message must not be empty")
	}
	if len(msg) > envelope.BinaryMaxPayload {
		return fmt.Errorf("message exceeds max payload size %d",
			envelope.BinaryMaxPayload)
	}

	key := server
	s.mu.RLock()
	peer, ok := s.peers[key]
	s.mu.RUnlock()
	if !ok {
		addr, err := net.ResolveUDPAddr("udp", server)
		if err != nil || !validPeerTarget(addr) {
			return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, server)
		}
		key = addr.String()
		s.mu.RLock()
		peer, ok = s.peers[key]
		s.mu.RUnlock()
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrPeerNotFound, server)
	}

	recipient := s.peerLabel(key)
	env := &envelope.Envelope{
		Type:      envelope.MSG,
		Payload:   []byte(msg),
		Sender:    s.name,
		Recipient: recipient,
		Timestamp: time.Now().UTC(),
		Seq:       0,
	}
	data, err := s.encodeEnvelope(peer.addr, env)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}

	// Record before writing: a MSG_ACK can arrive immediately and must find the row.
	s.recordIfChat(env.Sender, recipient, msg, env.Checksum,
		env.Timestamp.Format(time.RFC3339Nano), data)

	if _, err := s.Conn.WriteToUDP(data, peer.addr); err != nil {
		log.Error("failed to send message", "peer", server, "error", err)
		return err
	}
	log.Info("message sent", "peer", server, "bytes", len(data), "type", env.Type.String())
	return nil
}

func (s *Server) newPingJitter() time.Duration {
	if s.jitterMax <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(s.jitterMax) + 1))
}

func (s *Server) StartPing(interval time.Duration) {
	log.Info("ping loop started", "interval", interval.String(),
		"check_interval", PingCheckInterval.String(),
		"max_idle", maxIdleIntervals,
		"hello_retry", helloRetryInterval.String(),
		"hello_retries", maxHelloRetries,
		"ping_jitter", s.jitterMax.String())
	go func() {
		ticker := time.NewTicker(PingCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case now := <-ticker.C:
				s.checkPeers(now, interval)
			}
		}
	}()
}

type pingTarget struct {
	key       string
	addr      *net.UDPAddr
	recipient string
	missed    int
}

func formatDuration(d time.Duration) string {
	return fmt.Sprintf("%d ms", int(d/time.Millisecond))
}

// checkPeers retries the handshake for pending peers, pings live peers that
// missed a full interval, and removes peers idle for more than
// maxIdleIntervals. Removals are published once as a full peer list.
func (s *Server) checkPeers(now time.Time, interval time.Duration) {
	if interval <= 0 {
		interval = defaultPingInterval
	}

	var pings []pingTarget
	var hellos []*net.UDPAddr
	var removed []string
	var removedPending []string
	s.mu.Lock()
	for key, p := range s.peers {
		if !p.connected {
			if now.Sub(p.lastActivity) < helloRetryInterval {
				continue
			}
			if p.helloRetries >= maxHelloRetries {
				delete(s.peers, key)
				removedPending = append(removedPending, key)
				continue
			}
			p.helloRetries++
			p.lastActivity = now
			hellos = append(hellos, p.addr)
			continue
		}
		missed := int(now.Sub(p.lastActivity) / interval)
		if missed <= 0 {
			p.missed = 0
			continue
		}
		if missed > maxIdleIntervals {
			delete(s.peers, key)
			removed = append(removed, key)
			continue
		}
		if missed > p.missed {
			if now.Before(p.lastActivity.Add(interval + p.pingJitter)) {
				continue
			}
			p.missed = missed
			recipient := p.name
			if recipient == "" {
				recipient = key
			}
			pings = append(pings, pingTarget{
				key:       key,
				addr:      p.addr,
				recipient: recipient,
				missed:    missed,
			})
		}
	}
	s.mu.Unlock()

	for _, key := range removedPending {
		log.Info("pending peer removed", "peer", key)
	}
	for _, key := range removed {
		log.Info("peer removed", "peer", key)
	}
	if len(removed) > 0 {
		s.publish(EventPeers, s.PeerInfos())
	}
	for _, addr := range hellos {
		if err := s.sendHello(addr, envelope.HELLO); err != nil {
			log.Error("failed to retry HELLO", "peer", addr.String(), "error", err)
		}
	}
	for _, target := range pings {
		env := envelope.New(envelope.PING)
		env.Timestamp = time.Now().UTC()
		env.Sender = s.name
		env.Recipient = target.recipient
		data, err := s.encodeEnvelope(target.addr, env)
		if err != nil {
			log.Error("failed to encode ping", "peer", target.key, "error", err)
			continue
		}
		if _, err := s.Conn.WriteToUDP(data, target.addr); err != nil {
			log.Error("failed to send ping", "peer", target.key, "error", err)
		} else {
			log.Debug("ping sent", "peer", target.key, "missed", target.missed)
		}
	}
}

// DiscoverEndpoint asks a public uchat node for the source endpoint it
// observes and uses it as the advertised endpoint.
func (s *Server) DiscoverEndpoint(observer string) error {
	addr, err := net.ResolveUDPAddr("udp", observer)
	if err != nil || !validPeerTarget(addr) {
		return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, observer)
	}
	var nonce [envelope.EndpointNonceSize]byte
	if _, err := crand.Read(nonce[:]); err != nil {
		return fmt.Errorf("generate discovery nonce: %w", err)
	}
	env := envelope.New(envelope.ENDPOINT_QUERY)
	env.Payload = envelope.EncodeEndpointQuery(nonce)
	data, err := s.encodeEnvelope(addr, env)
	if err != nil {
		return fmt.Errorf("encode endpoint query: %w", err)
	}
	if _, err := s.Conn.WriteToUDP(data, addr); err != nil {
		return fmt.Errorf("send endpoint query: %w", err)
	}
	if err := s.Conn.SetReadDeadline(time.Now().Add(endpointDiscoveryTimeout)); err != nil {
		return fmt.Errorf("set discovery deadline: %w", err)
	}
	defer s.Conn.SetReadDeadline(time.Time{})

	buf := make([]byte, MaxMessageSize)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			return fmt.Errorf("read endpoint reply: %w", err)
		}
		reply := &envelope.Envelope{}
		if err := reply.UnmarshalBinary(buf[:n]); err != nil {
			continue
		}
		if err := reply.ValidateBinary(); err != nil {
			continue
		}
		if reply.Type != envelope.ENDPOINT_REPLY {
			continue
		}
		if !sameEndpoint(remote, addr) {
			continue
		}
		gotNonce, endpoint, err := envelope.DecodeEndpointReply(reply.Payload)
		if err != nil || gotNonce != nonce {
			continue
		}
		observed, err := net.ResolveUDPAddr("udp", endpoint)
		if err != nil || !validPeerTarget(observed) {
			continue
		}
		return s.SetAdvertise(observed.String())
	}
}

// handleEndpointQuery answers the observed source endpoint to any requester.
func (s *Server) handleEndpointQuery(remote *net.UDPAddr, env *envelope.Envelope) {
	nonce, err := envelope.DecodeEndpointQuery(env.Payload)
	if err != nil {
		log.Warn("invalid endpoint query", "remote", remote.String(),
			"error", err)
		return
	}
	payload, err := envelope.EncodeEndpointReply(nonce, remote.String())
	if err != nil {
		log.Warn("failed to encode endpoint reply", "remote", remote.String(),
			"error", err)
		return
	}
	reply := envelope.New(envelope.ENDPOINT_REPLY)
	reply.Payload = payload
	if err := s.send(remote, reply); err != nil {
		log.Error("failed to send endpoint reply", "remote", remote.String(),
			"error", err)
		return
	}
	log.Debug("endpoint reply sent", "remote", remote.String(),
		"endpoint", remote.String())
}

// SetAdvertise sets the public endpoint used in envelope fingerprints. It is
// for nodes behind a NAT, a 1:1 NAT or a container port mapping.
func (s *Server) SetAdvertise(endpoint string) error {
	addr, err := net.ResolveUDPAddr("udp", endpoint)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, endpoint)
	}
	if !validPeerTarget(addr) {
		return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, endpoint)
	}
	copied := &net.UDPAddr{
		IP:   append(net.IP(nil), addr.IP...),
		Port: addr.Port,
		Zone: addr.Zone,
	}
	s.advertised = copied
	return nil
}

// endpointID fingerprints the advertised endpoint when configured, otherwise
// the local endpoint as seen by remote.
func (s *Server) endpointID(remote *net.UDPAddr) [16]byte {
	if s.advertised != nil {
		return envelope.Fingerprint(s.advertised.String())
	}
	return envelope.Fingerprint(s.localAddressFor(remote).String())
}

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

// invalidPeerTarget returns the refusal reason for addr, or an empty string
// when addr can be used as a destination.
func invalidPeerTarget(addr *net.UDPAddr) string {
	if addr == nil {
		return "nil_address"
	}
	if addr.IP == nil {
		return "missing_ip"
	}
	if addr.Port == 0 {
		return "port_zero"
	}
	for _, rule := range invalidPeerIPRules {
		if rule.reject(addr.IP) {
			return rule.name
		}
	}
	return ""
}

// validPeerTarget reports whether addr can be used as a destination.
func validPeerTarget(addr *net.UDPAddr) bool {
	return invalidPeerTarget(addr) == ""
}

// isSelf reports whether addr is this node's own UDP endpoint.
func (s *Server) isSelf(addr *net.UDPAddr) bool {
	local, ok := s.Conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.Port != local.Port {
		return false
	}
	if local.IP != nil && !local.IP.IsUnspecified() {
		return local.IP.Equal(addr.IP)
	}
	if addr.IP.IsLoopback() {
		return true
	}
	src := s.localAddressFor(addr)
	return src != nil && src.IP.Equal(addr.IP) && src.Port == addr.Port
}

func sameEndpoint(a, b *net.UDPAddr) bool {
	return a != nil && b != nil && a.IP.Equal(b.IP) && a.Port == b.Port
}

// localAddressFor returns the local address used to reach remote. When the
// listener is bound to a wildcard address, it asks the routing table.
func (s *Server) localAddressFor(remote *net.UDPAddr) *net.UDPAddr {
	local, ok := s.Conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return remote
	}
	if local.IP != nil && !local.IP.IsUnspecified() {
		return local
	}
	conn, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		return local
	}
	defer conn.Close()
	src, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return local
	}
	return &net.UDPAddr{
		IP:   src.IP,
		Port: local.Port,
		Zone: local.Zone,
	}
}

func (s *Server) encodeEnvelope(remote *net.UDPAddr, env *envelope.Envelope) ([]byte, error) {
	env.SenderID = s.endpointID(remote)
	env.RecipientID = envelope.Fingerprint(remote.String())
	return env.MarshalBinary()
}

// decodeEnvelope parses the binary UDP envelope format.
func decodeEnvelope(data []byte) (*envelope.Envelope, error) {
	env := &envelope.Envelope{}
	if err := env.UnmarshalBinary(data); err != nil {
		return nil, err
	}
	return env, nil
}

// send fills the envelope sender and recipient, then writes the binary envelope.
func (s *Server) send(remote *net.UDPAddr, env *envelope.Envelope) error {
	env.Sender = s.name
	if env.Recipient == "" {
		env.Recipient = s.peerLabel(remote.String())
	}
	data, err := s.encodeEnvelope(remote, env)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	return s.Respond(remote, data)
}

// sendPing sends a PING envelope with the current timestamp.
func (s *Server) sendPing(remote *net.UDPAddr) error {
	env := envelope.New(envelope.PING)
	env.Timestamp = time.Now().UTC()
	return s.send(remote, env)
}

func (s *Server) Respond(remote *net.UDPAddr, data []byte) error {
	if _, err := s.Conn.WriteToUDP(data, remote); err != nil {
		log.Error("failed to respond to remote", "remote", remote.String(), "error", err)
		return err
	}
	log.Debug("response sent", "remote", remote.String(), "bytes", len(data))
	return nil
}

func (s *Server) Connect(server string) error {
	return s.connect(server, false)
}

func (s *Server) connect(server string, fromGossip bool) error {
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		log.Warn("failed to resolve peer", "peer", server, "error", err)
		return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, server)
	}
	if reason := invalidPeerTarget(addr); reason != "" {
		log.Warn("refusing invalid peer address", "peer", server,
			"resolved", addr.String(), "reason", reason)
		return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, server)
	}
	key := addr.String()
	if s.isSelf(addr) {
		log.Warn("refusing to connect to self", "peer", key)
		return fmt.Errorf("%w: cannot connect to self", ErrInvalidPeerAddress)
	}

	s.mu.Lock()
	if p, ok := s.peers[key]; ok {
		now := time.Now()
		p.lastActivity = now
		p.missed = 0
		p.pingJitter = s.newPingJitter()
		if !p.connected {
			p.helloRetries = 1
		}
		addr := p.addr
		s.mu.Unlock()
		log.Debug("peer already known, re-announcing", "peer", key)
		if err := s.sendHello(addr, envelope.HELLO); err != nil {
			log.Error("failed to send HELLO", "peer", server, "error", err)
		}
		return nil
	}
	if len(s.peers) >= maxPeers {
		s.mu.Unlock()
		return fmt.Errorf("%w: %d", ErrPeerLimitReached, maxPeers)
	}
	now := time.Now()
	s.peers[key] = &peer{
		addr:         addr,
		lastActivity: now,
		helloRetries: 1,
	}
	s.mu.Unlock()

	if fromGossip {
		log.Debug("gossip peer pending handshake", "peer", key)
	} else {
		log.Info("peer pending handshake", "peer", key)
	}
	if err := s.sendHello(addr, envelope.HELLO); err != nil {
		log.Error("failed to send HELLO", "peer", server, "error", err)
	}
	return nil
}

// touchPeer refreshes liveness for a known peer. allowPending selects whether
// a peer that has not completed the handshake may talk to us. It reports
// whether the peer exists and whether the envelope was accepted.
func (s *Server) touchPeer(addr *net.UDPAddr, allowPending bool) (known, accepted bool) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.peers {
		if p.addr.IP.Equal(addr.IP) && p.addr.Port == addr.Port {
			if !p.connected && !allowPending {
				return true, false
			}
			p.lastActivity = now
			p.missed = 0
			p.pingJitter = s.newPingJitter()
			return true, true
		}
	}
	return false, false
}

// sendReject tells an unknown peer why its envelope was not accepted.
func (s *Server) sendReject(remote *net.UDPAddr, reason uint8) {
	payload, err := envelope.EncodeReject(reason)
	if err != nil {
		log.Error("failed to encode REJECT payload", "error", err)
		return
	}
	env := envelope.New(envelope.REJECT)
	env.Payload = payload
	if err := s.send(remote, env); err != nil {
		log.Error("failed to send REJECT", "remote", remote.String(), "error", err)
	}
}

// peerLabel returns the known name for address, or address when unknown.
// It is used for stored message authors, not for log labels.
func (s *Server) peerLabel(address string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p, ok := s.peers[address]; ok && p.name != "" {
		return p.name
	}
	for _, p := range s.peers {
		if p.name != "" && p.addr.String() == address {
			return p.name
		}
	}
	return address
}

// PeerInfos returns peer addresses with the identity reported by HELLO.
func (s *Server) PeerInfos() []PeerInfo {
	type peerEntry struct {
		info PeerInfo
		port int
	}
	s.mu.RLock()
	entries := make([]peerEntry, 0, len(s.peers))
	for addr, p := range s.peers {
		if !p.connected {
			continue
		}
		entries = append(entries, peerEntry{
			info: PeerInfo{
				Address:   addr,
				Name:      p.name,
				Mode:      p.mode,
				PeerCount: p.peerCount,
				Latency:   formatDuration(p.rtt),
			},
			port: p.addr.Port,
		})
	}
	s.mu.RUnlock()

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].port != entries[j].port {
			return entries[i].port < entries[j].port
		}
		return entries[i].info.Address < entries[j].info.Address
	})
	out := make([]PeerInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.info)
	}
	log.Debug("peers listed", "count", len(out))
	return out
}

// markDelivered flags the stored message identified by checksum as delivered.
func (s *Server) markDelivered(checksum string) {
	if checksum == "" || s.recorder == nil {
		return
	}
	if err := s.recorder.Deliver(checksum); err != nil {
		log.Error("failed to mark message delivered", "checksum", checksum, "error", err)
		return
	}
	log.Debug("message marked delivered", "checksum", checksum)
	s.publish(EventMessageAck, ackPayload{Checksum: checksum, Delivered: true})
}

func (s *Server) recordIfChat(sender, recipient, msg, checksum, sentAt string, raw []byte) {
	if s.recorder == nil {
		return
	}
	stored, inserted, err := s.recorder.Record(
		sender, recipient, msg, checksum, sentAt, raw)
	if err != nil {
		return
	}
	if inserted {
		s.publish(EventMessage, stored)
	}
}

func (s *Server) Close() error {
	if err := s.Conn.Close(); err != nil {
		log.Error("failed to close UDP connection", "port", s.Port, "error", err)
		return err
	}
	s.once.Do(func() { close(s.stopCh) })
	log.Info("UDP server closed", "port", s.Port)
	return nil
}
