package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/store"
)

// MaxMessageSize is the maximum serialized UDP envelope size. It keeps an
// IPv6 packet inside a 1300-byte MTU: 1252 + 40 + 8 = 1300.
const MaxMessageSize = 1252

// MaxNameSize is the maximum node-name size in bytes.
const MaxNameSize = 16

// BinaryFormat mirrors the wire-format switch for the web client.
const BinaryFormat = envelope.BinaryFormat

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
	// maxMissedPing is the number of missed ping intervals before offline.
	maxMissedPing = 3
)

// Node modes advertised in the HELLO payload.
const (
	ModeNode     = "node"
	ModeHeadless = "headless"
)

// Peer statuses exposed by the API and the web UI.
const (
	PeerStatusOnline  = "online"
	PeerStatusAbsent  = "absent"
	PeerStatusOffline = "offline"
)

// PeerInfo is a peer address with the identity reported by HELLO.
type PeerInfo struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Status  string `json:"status"`
	Latency string `json:"latency,omitempty"`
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
	lastActivity time.Time
	lastHello    time.Time
	missed       int
	rtt          time.Duration
}

type helloPayload struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type rejectPayload struct {
	Reason string `json:"reason"`
}

type Server struct {
	Port     int
	Conn     *net.UDPConn
	peers    map[string]*peer
	recorder Recorder
	mu       sync.RWMutex
	sinkMu   sync.RWMutex
	sink     EventSink
	stopCh   chan struct{}
	once     sync.Once
	name     string
	mode     string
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
		Port:     port,
		Conn:     conn,
		peers:    make(map[string]*peer),
		recorder: recorder,
		stopCh:   make(chan struct{}),
		name:     name,
		mode:     mode,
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

		env, isBinary, err := decodeEnvelope(buf[:n])
		if err != nil {
			if isBinary {
				log.Warn("invalid binary envelope, dropping message",
					"remote", remote.String(), "error", err)
				continue
			}
			if !s.touchPeer(remote) {
				log.Warn("rejected non-envelope message from unknown peer",
					"remote", remote.String(), "bytes", n)
				s.sendReject(remote, "unknown_peer")
				continue
			}
			log.Debug("received non-envelope message, treating as chat", "remote", remote.String(), "bytes", n)
			s.handleRaw(remote, string(buf[:n]))
			continue
		}

		if isBinary {
			if err := env.ValidateBinary(); err != nil {
				log.Warn("invalid binary envelope checksum, dropping message",
					"remote", remote.String(), "error", err)
				continue
			}
			env.Sender = s.peerLabel(remote.String())
			env.Recipient = s.name
			if env.SenderID != envelope.Fingerprint(remote.String()) {
				log.Warn("sender fingerprint mismatch, dropping message",
					"remote", remote.String())
				continue
			}
			localID := envelope.Fingerprint(s.localAddressFor(remote).String())
			if env.RecipientID != ([16]byte{}) && env.RecipientID != localID {
				log.Warn("recipient fingerprint mismatch, dropping message",
					"remote", remote.String())
				continue
			}
		} else if err := env.Validate(); err != nil {
			log.Warn("invalid envelope checksum, dropping message", "remote", remote.String(), "error", err)
			continue
		}

		known := s.touchPeer(remote)
		if !known && env.Type != envelope.HELLO {
			if env.Type != envelope.REJECT {
				log.Warn("rejected envelope from unknown peer",
					"remote", remote.String(), "type", env.Type.String())
				s.sendReject(remote, "unknown_peer")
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
			pong := envelope.New(envelope.PONG)
			pong.Payload = []byte(env.Timestamp.Format(time.RFC3339Nano))
			if err := s.send(remote, pong); err != nil {
				log.Error("failed to respond PONG", "remote", remote.String(), "error", err)
			}
		case envelope.PONG:
			log.Debug("PONG received", "remote", remote.String())
			if tsStr := string(env.Payload); tsStr != "" {
				if t, err := time.Parse(time.RFC3339Nano, tsStr); err == nil {
					rtt := time.Since(t)
					s.mu.Lock()
					p, ok := s.peers[remote.String()]
					if ok {
						p.rtt = rtt
						changed := PeerInfo{
							Address: remote.String(),
							Name:    p.name,
							Mode:    p.mode,
							Status:  peerStatus(p.missed),
							Latency: formatDuration(p.rtt),
						}
						s.publish(EventPeer, changed)
					}
					s.mu.Unlock()
					log.Debug("RTT measured", "remote", remote.String(), "rtt", formatDuration(rtt))
				} else {
					log.Warn("PONG timestamp invalid, ignored", "remote", remote.String())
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
				ackEnv := envelope.New(envelope.MSG_ACK)
				ackEnv.Recipient = env.Sender
				ackEnv.Payload = []byte(env.Checksum)
				if err := s.send(remote, ackEnv); err != nil {
					log.Error("failed to send MSG_ACK", "remote", remote.String(), "error", err)
				} else {
					log.Info("MSG_ACK sent", "remote", remote.String(), "checksum", env.Checksum)
					s.markDelivered(env.Checksum)
				}
			}
		case envelope.MSG_ACK:
			checksum := string(env.Payload)
			if checksum != "" {
				s.markDelivered(checksum)
			}
		case envelope.PEERS:
			log.Debug("PEERS received", "remote", remote.String())
		case envelope.REJECT:
			var rejection rejectPayload
			_ = json.Unmarshal(env.Payload, &rejection)
			log.Debug("REJECT received", "remote", remote.String(),
				"reason", rejection.Reason)
			s.handleReject(remote, rejection.Reason)
		default:
			log.Warn("unknown envelope type", "type", env.Type.String(), "remote", remote.String())
		}
	}
}

func (s *Server) handleHello(remote *net.UDPAddr, env *envelope.Envelope) {
	name, mode := s.learnFromHello(remote, env)
	log.Debug("HELLO received", "remote", remote.String(), "name", name, "mode", mode)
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
	name, mode := s.learnFromHello(remote, env)
	log.Debug("HELLO_ACK received", "remote", remote.String(),
		"name", name, "mode", mode)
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
		env, isBinary, err := decodeEnvelope(msg.RawEnvelope)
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
		if isBinary {
			if err := env.ValidateBinary(); err != nil {
				log.Warn("pending binary checksum is invalid",
					"remote", remote.String(), "checksum", msg.Checksum, "error", err)
				continue
			}
		} else if err := env.Validate(); err != nil {
			log.Warn("pending envelope checksum is invalid",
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

func (s *Server) learnFromHello(remote *net.UDPAddr, env *envelope.Envelope) (string, string) {
	name := env.Sender
	mode := ""
	var hello helloPayload
	if err := json.Unmarshal(env.Payload, &hello); err != nil {
		log.Warn("invalid HELLO payload", "remote", remote.String(), "error", err)
	} else {
		if hello.Name != "" {
			name = hello.Name
		}
		if hello.Type == ModeNode || hello.Type == ModeHeadless {
			mode = hello.Type
		} else if hello.Type != "" {
			log.Warn("invalid HELLO mode", "remote", remote.String(), "mode", hello.Type)
		}
	}
	s.learnPeer(remote, name, mode)
	return name, mode
}

func (s *Server) sendHello(remote *net.UDPAddr, typ envelope.EnvelopeType) error {
	payload, err := json.Marshal(helloPayload{Type: s.mode, Name: s.name})
	if err != nil {
		return fmt.Errorf("marshal HELLO payload: %w", err)
	}
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
}

// learnPeer records the identity of a known peer, or adds a peer discovered
// through HELLO when the peer limit allows it.
func (s *Server) learnPeer(addr *net.UDPAddr, name, mode string) {
	if name == "" && mode == "" {
		return
	}
	if name != "" {
		if err := ValidateName(name); err != nil {
			log.Warn("invalid peer name", "remote", addr.String(), "error", err)
			return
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
			oldName, oldMode := p.name, p.mode
			oldStatus := peerStatus(p.missed)
			if name != "" {
				p.name = name
			}
			if mode != "" {
				p.mode = mode
			}
			p.lastActivity = now
			p.missed = 0
			key, found = k, true
			if oldName != p.name || oldMode != p.mode || oldStatus != PeerStatusOnline {
				changed = PeerInfo{
					Address: key,
					Name:    p.name,
					Mode:    p.mode,
					Status:  PeerStatusOnline,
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
			lastActivity: now,
		}
		key, found, added = addr.String(), true, true
		changed = PeerInfo{
			Address: key,
			Name:    name,
			Mode:    mode,
			Status:  PeerStatusOnline,
		}
	}
	s.mu.Unlock()

	switch {
	case added:
		log.Info("peer discovered by HELLO", "peer", key, "name", name, "mode", mode)
	case found:
		log.Debug("peer identified", "peer", key, "name", name, "mode", mode)
	default:
		log.Warn("HELLO from unknown peer ignored: peer limit reached",
			"remote", addr.String(), "name", name, "mode", mode)
	}
	if found && (added || changed.Address != "") {
		s.publish(EventPeer, changed)
	}
}

func (s *Server) handleRaw(remote *net.UDPAddr, msg string) {
	log.Debug("legacy raw message received", "remote", remote.String(), "bytes", len(msg))
	switch msg {
	case "ping":
		if err := s.Respond(remote, []byte("pong")); err != nil {
			log.Error("failed to respond to ping", "remote", remote.String(), "error", err)
		}
	case "pong":
	default:
		if len(msg) > MaxMessageSize {
			return
		}
		s.recordIfChat(s.peerLabel(remote.String()), s.name, msg, "", "", nil)
	}
}

func (s *Server) SendMsg(server string, msg string) error {
	if msg == "" {
		return fmt.Errorf("message must not be empty")
	}
	if len(msg) > MaxMessageSize {
		return fmt.Errorf("message exceeds max size %d", MaxMessageSize)
	}

	s.mu.RLock()
	peer, ok := s.peers[server]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("server not connected to %s", server)
	}

	recipient := s.peerLabel(server)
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
	if len(data) > MaxMessageSize {
		return fmt.Errorf("message envelope exceeds max size %d", MaxMessageSize)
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

func (s *Server) StartPing(interval time.Duration) {
	log.Info("ping loop started", "interval", interval.String(),
		"check_interval", PingCheckInterval.String(), "max_missed", maxMissedPing)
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

// peerStatus maps a missed-ping count to the public peer state.
func peerStatus(missed int) string {
	switch {
	case missed <= 0:
		return PeerStatusOnline
	case missed <= maxMissedPing:
		return PeerStatusAbsent
	default:
		return PeerStatusOffline
	}
}
func formatDuration(d time.Duration) string {
	return fmt.Sprintf("%d ms", int(d/time.Millisecond))
}

// checkPeers pings peers that missed a full interval and marks peers offline
// once they exceeded maxMissedPing intervals without any activity. Offline
// peers stay listed but are no longer pinged.
func (s *Server) checkPeers(now time.Time, interval time.Duration) {
	if interval <= 0 {
		return
	}

	var targets []pingTarget
	var offline []string
	var changed []PeerInfo
	s.mu.Lock()
	for key, p := range s.peers {
		oldStatus := peerStatus(p.missed)
		missed := int(now.Sub(p.lastActivity) / interval)
		if missed <= 0 {
			p.missed = 0
			continue
		}
		if missed > maxMissedPing {
			if p.missed <= maxMissedPing {
				p.missed = maxMissedPing + 1
				offline = append(offline, key)
				if oldStatus != PeerStatusOffline {
					changed = append(changed, PeerInfo{
						Address: key,
						Name:    p.name,
						Mode:    p.mode,
						Status:  PeerStatusOffline,
					})
				}
			}
			continue
		}
		if missed > p.missed {
			p.missed = missed
			if status := peerStatus(missed); status != oldStatus {
				changed = append(changed, PeerInfo{
					Address: key,
					Name:    p.name,
					Mode:    p.mode,
					Status:  status,
				})
			}
			recipient := p.name
			if recipient == "" {
				recipient = key
			}
			targets = append(targets, pingTarget{
				key:       key,
				addr:      p.addr,
				recipient: recipient,
				missed:    missed,
			})
		}
	}
	s.mu.Unlock()

	for _, info := range changed {
		s.publish(EventPeer, info)
	}
	for _, key := range offline {
		log.Info("peer offline", "peer", key, "missed", maxMissedPing+1)
	}
	for _, target := range targets {
		env := envelope.New(envelope.PING)
		env.Timestamp = time.Now().UTC()
		env.Sender = s.name
		env.Recipient = target.recipient
		data, err := s.encodeEnvelope(target.addr, env)
		if err != nil {
			log.Error("failed to encode ping", "peer", target.key, "error", err)
			continue
		}
		if len(data) > MaxMessageSize {
			log.Error("ping envelope exceeds max size", "peer", target.key)
			continue
		}
		if _, err := s.Conn.WriteToUDP(data, target.addr); err != nil {
			log.Error("failed to send ping", "peer", target.key, "error", err)
		} else {
			log.Debug("ping sent", "peer", target.key, "missed", target.missed)
		}
	}
}

// endpointID fingerprints the local endpoint as seen by remote.
func (s *Server) endpointID(remote *net.UDPAddr) [16]byte {
	return envelope.Fingerprint(s.localAddressFor(remote).String())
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
	if envelope.BinaryFormat {
		env.SenderID = s.endpointID(remote)
		env.RecipientID = envelope.Fingerprint(remote.String())
		return env.MarshalBinary()
	}
	env.SetChecksum()
	return env.MarshalJSON()
}

// decodeEnvelope accepts both wire formats during the comparison phase.
func decodeEnvelope(data []byte) (*envelope.Envelope, bool, error) {
	env := &envelope.Envelope{}
	if len(data) >= len(envelope.BinaryMagic) &&
		string(data[:len(envelope.BinaryMagic)]) == envelope.BinaryMagic {
		if err := env.UnmarshalBinary(data); err != nil {
			return nil, true, err
		}
		return env, true, nil
	}
	if err := env.UnmarshalJSON(data); err != nil {
		return nil, false, err
	}
	return env, false, nil
}

// send fills the envelope sender, recipient and checksum, then writes it.
func (s *Server) send(remote *net.UDPAddr, env *envelope.Envelope) error {
	env.Sender = s.name
	if env.Recipient == "" {
		env.Recipient = s.peerLabel(remote.String())
	}
	data, err := s.encodeEnvelope(remote, env)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	if len(data) > MaxMessageSize {
		return fmt.Errorf("envelope exceeds max size %d", MaxMessageSize)
	}
	return s.Respond(remote, data)
}

// sendPing sends a PING envelope with the current timestamp to the remote peer.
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
	s.mu.Lock()
	if p, ok := s.peers[server]; ok {
		now := time.Now()
		p.lastActivity = now
		p.missed = 0
		addr := p.addr
		s.mu.Unlock()
		log.Debug("peer already known, re-announcing", "peer", server)
		if err := s.sendHello(addr, envelope.HELLO); err != nil {
			log.Error("failed to send HELLO", "peer", server, "error", err)
		}
		return nil
	}
	if len(s.peers) >= maxPeers {
		s.mu.Unlock()
		return fmt.Errorf("maximum number of peers (%d) reached", maxPeers)
	}
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		s.mu.Unlock()
		log.Error("failed to resolve peer", "peer", server, "error", err)
		return fmt.Errorf("resolve %s: %w", server, err)
	}
	now := time.Now()
	s.peers[server] = &peer{addr: addr, lastActivity: now}
	s.mu.Unlock()

	log.Info("peer added", "peer", server)
	s.publish(EventPeer, PeerInfo{
		Address: server,
		Status:  PeerStatusOnline,
	})
	if err := s.sendHello(addr, envelope.HELLO); err != nil {
		log.Error("failed to send HELLO", "peer", server, "error", err)
	}
	return nil
}

// touchPeer resets liveness for a known peer and reports whether it exists.
func (s *Server) touchPeer(addr *net.UDPAddr) bool {
	now := time.Now()
	var changed PeerInfo
	s.mu.Lock()
	for key, p := range s.peers {
		if p.addr.IP.Equal(addr.IP) && p.addr.Port == addr.Port {
			wasOffline := peerStatus(p.missed) != PeerStatusOnline
			p.lastActivity = now
			p.missed = 0
			if wasOffline {
				changed = PeerInfo{
					Address: key,
					Name:    p.name,
					Mode:    p.mode,
					Status:  PeerStatusOnline,
				}
			}
			s.mu.Unlock()
			if changed.Address != "" {
				s.publish(EventPeer, changed)
			}
			return true
		}
	}
	s.mu.Unlock()
	return false
}

// sendReject tells an unknown peer why its envelope was not accepted.
func (s *Server) sendReject(remote *net.UDPAddr, reason string) {
	payload, err := json.Marshal(rejectPayload{Reason: reason})
	if err != nil {
		log.Error("failed to marshal REJECT payload", "error", err)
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
		entries = append(entries, peerEntry{
			info: PeerInfo{
				Address: addr,
				Name:    p.name,
				Mode:    p.mode,
				Status:  peerStatus(p.missed),
				Latency: formatDuration(p.rtt),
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
