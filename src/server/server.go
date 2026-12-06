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
		store:     store,
		stopCh:    make(chan struct{}),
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
	if knownPeer, ok := s.peers[key]; ok {
		now := time.Now()
		knownPeer.lastActivity = now
		knownPeer.missed = 0
		knownPeer.pingJitter = s.newPingJitter()
		if !knownPeer.connected {
			knownPeer.helloRetries = 1
		}
		peerAddr := knownPeer.addr
		s.mu.Unlock()
		log.Debug("peer already known, re-announcing", "peer", key)
		if err := s.sendHello(peerAddr, envelope.HELLO); err != nil {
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

func (s *Server) Close() error {
	if err := s.Conn.Close(); err != nil {
		log.Error("failed to close UDP connection", "port", s.Port, "error", err)
		return err
	}
	s.once.Do(func() { close(s.stopCh) })
	log.Info("UDP server closed", "port", s.Port)
	return nil
}
