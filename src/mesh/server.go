package mesh

import (
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/Yarg-mirror/muh/src/log"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

func New(port int, name string, mode NodeMode) (*Server, error) {
	if mode != ModeNode && mode != ModeHeadless {
		return nil, fmt.Errorf("unknown node mode %d", mode)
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
	srv := newServerState(port, conn, name, mode, id)
	log.Info("UDP server created", "port", port, "name", name, "mode", mode)
	return srv, nil
}

func listenUDP(port int) (*net.UDPConn, error) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		log.Error("failed to listen on UDP port", "port", port, "error", err)
		return nil, fmt.Errorf("listen on udp:%d: %w", port, err)
	}
	return conn, nil
}

func newServerState(port int, conn *net.UDPConn, name string, mode NodeMode, id *identity.Identity) *Server {
	srv := &Server{
		Port:      port,
		Conn:      conn,
		peers:     make(map[netip.AddrPort]*peer),
		directory: make(map[identity.Fingerprint]netip.AddrPort),
		searches:  make(map[identity.Fingerprint]*peerSearch),
		stopCh:    make(chan struct{}),
		serveDone: make(chan struct{}),
		name:      name,
		mode:      mode,
		identity:  id,
		jitterMax: defaultPingJitterMax,
	}
	listenPort := uint16(conn.LocalAddr().(*net.UDPAddr).Port)
	srv.lanCandidates = collectLanCandidates(listenPort)
	return srv
}

// SetIdentity remplace l'identité éphémère de New par l'identité durable.
// À appeler avant Serve/Connect ; un id nil est ignoré.
func (s *Server) SetIdentity(id *identity.Identity) {
	if id != nil {
		s.identity = id
		log.Info("node identity configured", "id", fmt.Sprintf("%x", id.ID()))
	}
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

	target, known, err := s.registerPeer(s.plannedDialAddr(addr))
	if err != nil {
		return err
	}
	s.logConnectOutcome(addr, known, fromGossip)
	s.sendHello(target, envelope.HELLO)
	return nil
}

func (s *Server) logConnectOutcome(addr *net.UDPAddr, known, fromGossip bool) {
	if known {
		log.Debug("peer already known, re-announcing", "remote", addr.String())
	} else if fromGossip {
		log.Debug("gossip peer pending handshake", "remote", addr.String())
	} else {
		log.Info("peer pending handshake", "remote", addr.String())
	}
}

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
	key := endpointKey(addr)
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
func (s *Server) insertNewPeerLocked(key netip.AddrPort, addr *net.UDPAddr) {
	s.peers[key] = &peer{
		addr: addr, lastActivity: time.Now(), helloRetries: 1,
	}
}

func (s *Server) Close() error {
	s.serveMu.Lock()
	serving := s.lifecycle == lifecycleServing
	s.lifecycle = lifecycleClosed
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
