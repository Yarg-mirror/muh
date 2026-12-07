package server

import (
	"fmt"
	"github.com/kane/uchat/src/log"
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
)

func New(port int, store Store, name, mode string) (*Server, error) {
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
	srv := &Server{
		Port:      port,
		Conn:      conn,
		peers:     make(map[string]*peer),
		retries:   make(map[string]*retryEntry),
		store:     store,
		stopCh:    make(chan struct{}),
		serveDone: make(chan struct{}),
		name:      name,
		mode:      mode,
		jitterMax: defaultPingJitterMax,
	}
	log.Info("UDP server created", "port", port, "name", name, "mode", mode)
	return srv, nil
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
		log.Warn("refusing to connect to self", "peer", addr.String())
		return fmt.Errorf("%w: cannot connect to self", ErrInvalidPeerAddress)
	}

	target, known, err := s.registerPeer(addr)
	if err != nil {
		return err
	}
	if known {
		log.Debug("peer already known, re-announcing", "peer", addr.String())
	} else if fromGossip {
		log.Debug("gossip peer pending handshake", "peer", addr.String())
	} else {
		log.Info("peer pending handshake", "peer", addr.String())
	}
	if err := s.sendHello(target, envelope.HELLO); err != nil {
		log.Error("failed to send HELLO", "peer", endpoint, "error", err)
	}
	return nil
}

// resolvePeerTarget resolves and validates a peer endpoint.
func resolvePeerTarget(endpoint string) (*net.UDPAddr, error) {
	addr, err := net.ResolveUDPAddr("udp", endpoint)
	if err != nil {
		log.Warn("failed to resolve peer", "peer", endpoint, "error", err)
		return nil, fmt.Errorf("%w: %s", ErrInvalidPeerAddress, endpoint)
	}
	if reason := invalidPeerTarget(addr); reason != "" {
		log.Warn("refusing invalid peer address", "peer", endpoint,
			"resolved", addr.String(), "reason", reason)
		return nil, fmt.Errorf("%w: %s", ErrInvalidPeerAddress, endpoint)
	}
	return addr, nil
}

// registerPeer adds or refreshes a peer and returns its handshake target.
// The known result reports whether the peer already existed.
func (s *Server) registerPeer(addr *net.UDPAddr) (*net.UDPAddr, bool, error) {
	key := addr.String()
	s.mu.Lock()
	if knownPeer, ok := s.peers[key]; ok {
		now := time.Now()
		knownPeer.lastActivity = now
		knownPeer.missed = 0
		knownPeer.pingJitter = s.newPingJitter()
		if !knownPeer.connected {
			knownPeer.helloRetries = 1
		}
		target := knownPeer.addr
		s.mu.Unlock()
		return target, true, nil
	}
	if len(s.peers) >= maxPeers {
		s.mu.Unlock()
		return nil, false, fmt.Errorf("%w: %d", ErrPeerLimitReached, maxPeers)
	}
	now := time.Now()
	s.peers[key] = &peer{
		addr:         addr,
		lastActivity: now,
		helloRetries: 1,
	}
	s.mu.Unlock()
	return addr, false, nil
}

func (s *Server) Close() error {
	s.serveMu.Lock()
	s.closed = true
	serving := s.serving
	s.serveMu.Unlock()

	err := s.Conn.Close()
	s.once.Do(func() { close(s.stopCh) })
	s.pingWG.Wait()
	if serving {
		<-s.serveDone
	}
	if err != nil {
		log.Error("failed to close UDP connection", "port", s.Port, "error", err)
		return err
	}
	log.Info("UDP server closed", "port", s.Port)
	return nil
}
