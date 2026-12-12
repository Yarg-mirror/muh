package server

import (
	"fmt"
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/log"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

func New(port int, store Store, name, mode string) (*Server, error) {
	if mode != ModeHeadless {
		mode = ModeNode
	}
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	id, err := identity.Generate()
	if err != nil {
		return nil, fmt.Errorf("generate node identity: %w", err)
	}
	conn, err := listenUDP(port)
	if err != nil {
		return nil, err
	}
	srv := newServerState(port, conn, store, name, mode, id)
	log.Info("UDP server created", "port", port, "name", name, "mode", mode)
	return srv, nil
}

// listenUDP opens the UDP socket or reports the wrapped listen failure.
func listenUDP(port int) (*net.UDPConn, error) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		log.Error("failed to listen on UDP port", "port", port, "error", err)
		return nil, fmt.Errorf("listen on udp:%d: %w", port, err)
	}
	return conn, nil
}

// newServerState builds the Server value around an open socket and a
// generated identity.
func newServerState(port int, conn *net.UDPConn, store Store, name, mode string, id *identity.Identity) *Server {
	return &Server{
		Port:      port,
		Conn:      conn,
		peers:     make(map[string]*peer),
		retries:   make(map[string]*retryEntry),
		store:     store,
		stopCh:    make(chan struct{}),
		serveDone: make(chan struct{}),
		name:      name,
		mode:      mode,
		identity:  id,
		jitterMax: defaultPingJitterMax,
	}
}

// SetIdentity remplace l'identité éphémère créée par New par l'identité
// durable du nœud. À appeler avant Serve et avant tout Connect ; un id nil
// est ignoré (l'identité éphémère est conservée).
func (s *Server) SetIdentity(id *identity.Identity) {
	if id != nil {
		s.identity = id
		log.Info("node identity configured", "id", fmt.Sprintf("%x", id.ID()))
	}
}

// ID retourne le fingerprint 16 octets de la clé publique du nœud.
func (s *Server) ID() [16]byte {
	if s.identity == nil {
		return [16]byte{}
	}
	return s.identity.ID()
}

func (s *Server) Connect(server string) error {
	return s.connect(server, false)
}

func (s *Server) connect(endpoint string, fromGossip bool) error {
	addr, err := resolvePeerTarget(endpoint)
	if err != nil {
		return err
	}
	if s.isSelf(addr) {
		log.Warn("refusing to connect to self", "remote", addr.String())
		return fmt.Errorf("%w: cannot connect to self", ErrInvalidPeerAddress)
	}

	target, known, err := s.registerPeer(addr)
	if err != nil {
		return err
	}
	s.logConnectOutcome(addr, known, fromGossip)
	s.sendHello(target, envelope.HELLO)
	return nil
}

// logConnectOutcome logs how a connect attempt found its target.
func (s *Server) logConnectOutcome(addr *net.UDPAddr, known, fromGossip bool) {
	if known {
		log.Debug("peer already known, re-announcing", "remote", addr.String())
	} else if fromGossip {
		log.Debug("gossip peer pending handshake", "remote", addr.String())
	} else {
		log.Info("peer pending handshake", "remote", addr.String())
	}
}

// resolvePeerTarget resolves and validates a peer endpoint.
func resolvePeerTarget(endpoint string) (*net.UDPAddr, error) {
	addr, err := net.ResolveUDPAddr("udp", endpoint)
	if err != nil {
		log.Warn("failed to resolve peer", "remote", endpoint, "error", err)
		return nil, fmt.Errorf("%w: %s", ErrInvalidPeerAddress, endpoint)
	}
	if reason := invalidPeerTarget(addr); reason != "" {
		log.Warn("refusing invalid peer address", "remote", endpoint,
			"resolved", addr.String(), "reason", reason)
		return nil, fmt.Errorf("%w: %s", ErrInvalidPeerAddress, endpoint)
	}
	return addr, nil
}

// refreshKnownPeerLocked refreshes activity on a known peer and
// returns its handshake target. Caller must hold s.mu.
func (s *Server) refreshKnownPeerLocked(knownPeer *peer) *net.UDPAddr {
	knownPeer.lastActivity = time.Now()
	knownPeer.missed = 0
	knownPeer.pingJitter = s.newPingJitter()
	if !knownPeer.connected {
		knownPeer.helloRetries = 1
	}
	return knownPeer.addr
}

// registerPeer adds or refreshes a peer and returns its handshake target.
// The known result reports whether the peer already existed.
func (s *Server) registerPeer(addr *net.UDPAddr) (*net.UDPAddr, bool, error) {
	key := addr.String()
	s.mu.Lock()
	if knownPeer, ok := s.peers[key]; ok {
		target := s.refreshKnownPeerLocked(knownPeer)
		s.mu.Unlock()
		return target, true, nil
	}
	if len(s.peers) >= maxPeers {
		s.mu.Unlock()
		return nil, false, fmt.Errorf("%w: %d", ErrPeerLimitReached, maxPeers)
	}
	s.insertNewPeerLocked(key, addr)
	s.mu.Unlock()
	return addr, false, nil
}

// insertNewPeerLocked adds a pending peer. Caller must hold s.mu.
func (s *Server) insertNewPeerLocked(key string, addr *net.UDPAddr) {
	s.peers[key] = &peer{
		addr: addr, lastActivity: time.Now(), helloRetries: 1,
	}
}

func (s *Server) Close() error {
	s.serveMu.Lock()
	s.closed = true
	serving := s.serving
	s.serveMu.Unlock()

	s.goodbyeOnce.Do(s.sendGoodbyes)
	err := s.Conn.Close()
	s.once.Do(func() { close(s.stopCh) })
	s.pingWG.Wait()
	if serving {
		<-s.serveDone
	}
	if err != nil {
		return log.Fail("close UDP connection", err, "port", s.Port)
	}
	log.Info("UDP server closed", "port", s.Port)
	return nil
}
