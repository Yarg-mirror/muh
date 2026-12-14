package mesh

import (
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

// StartPing starts the periodic peer liveness and message retry loop.
func (s *Server) StartPing(interval time.Duration) {
	s.pingOnce.Do(func() { s.startPing(interval) })
}

// pingLoop runs the periodic liveness scan and retry sweep until stopped.
func (s *Server) pingLoop(interval time.Duration) {
	defer s.pingWG.Done()
	ticker := time.NewTicker(pingCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case now := <-ticker.C:
			s.checkPeers(now, interval)
			if s.hooks.OnTick != nil {
				s.hooks.OnTick(now)
			}
		}
	}
}

func (s *Server) startPing(interval time.Duration) {
	log.Info("ping loop started", "interval", interval.String(),
		"check_interval", pingCheckInterval.String(),
		"max_idle", maxIdleIntervals,
		"hello_retry", helloRetryInterval.String(),
		"hello_retries", maxHelloRetries,
		"ping_jitter", s.jitterMax.String())
	s.pingWG.Add(1)
	go s.pingLoop(interval)
}

// peerChecks is the work collected by one liveness scan.
type peerChecks struct {
	pings          []pingTarget
	hellos         []*net.UDPAddr
	removed        []*net.UDPAddr
	removedPending []netip.AddrPort
}

// checkPeers retries pending handshakes, pings live peers idle one interval,
// and removes peers idle over maxIdleIntervals, publishing removals once.
func (s *Server) checkPeers(now time.Time, interval time.Duration) {
	if interval <= 0 {
		interval = defaultPingInterval
	}
	checks := s.collectPeerChecks(now, interval)
	s.expirePeers(checks)
	s.retryHellos(checks.hellos)
	s.sendLivenessPings(checks.pings)
}

// collectPeerChecks scans peers under one lock and returns the pending work.
func (s *Server) collectPeerChecks(now time.Time, interval time.Duration) peerChecks {
	checks := peerChecks{}
	s.mu.Lock()
	s.collectPendingPeerChecksLocked(now, &checks)
	s.collectConnectedPeerChecksLocked(now, interval, &checks)
	s.mu.Unlock()
	return checks
}

// collectPendingPeerChecksLocked processes pending (not connected) peers.
// Caller must hold s.mu.
func (s *Server) collectPendingPeerChecksLocked(now time.Time, checks *peerChecks) {
	for key, peer := range s.peers {
		if peer.connected {
			continue
		}
		if now.Sub(peer.lastActivity) < helloRetryInterval {
			continue
		}
		if peer.helloRetries >= maxHelloRetries {
			s.abandonPendingPeerLocked(key, peer, now, checks)
			continue
		}
		peer.helloRetries++
		peer.lastActivity = now
		checks.hellos = append(checks.hellos, peer.addr)
	}
}

// collectConnectedPeerChecksLocked processes connected peers.
// Caller must hold s.mu.
func (s *Server) collectConnectedPeerChecksLocked(now time.Time, interval time.Duration, checks *peerChecks) {
	for key, peer := range s.peers {
		if !peer.connected {
			continue
		}
		s.collectConnectedPeerLocked(now, interval, key, peer, checks)
	}
}

// collectConnectedPeerLocked decides expiry vs ping for one connected peer.
// Caller must hold s.mu.
func (s *Server) collectConnectedPeerLocked(now time.Time, interval time.Duration, key netip.AddrPort, peer *peer, checks *peerChecks) {
	missed := int(now.Sub(peer.lastActivity) / interval)
	if missed <= 0 {
		peer.missed = 0
		return
	}
	if missed > maxIdleIntervals {
		s.dropExpiredPeerLocked(key, peer, checks)
		return
	}
	if missed <= peer.missed || now.Before(peer.lastActivity.Add(interval+peer.pingJitter)) {
		return
	}
	peer.missed = missed
	checks.pings = append(checks.pings, pingTarget{
		key: key, addr: peer.addr, recipient: pingRecipient(key, peer), missed: missed,
	})
}

func (s *Server) abandonPendingPeerLocked(key netip.AddrPort, peer *peer,
	now time.Time, checks *peerChecks,
) {
	if next := s.advanceDialPlanLocked(key, peer, now); next != nil {
		checks.hellos = append(checks.hellos, next)
		return
	}
	delete(s.peers, key)
	checks.removedPending = append(checks.removedPending, key)
}

func (s *Server) dropExpiredPeerLocked(key netip.AddrPort, peer *peer, checks *peerChecks) {
	s.unindexPeerLocked(key, peer)
	if next := s.advanceDialPlanLocked(key, peer, time.Now()); next != nil {
		checks.hellos = append(checks.hellos, next)
		return
	}
	delete(s.peers, key)
	checks.removed = append(checks.removed, peer.addr)
}

func pingRecipient(key netip.AddrPort, peer *peer) string {
	if peer.name != "" {
		return peer.name
	}
	return key.String()
}

func (s *Server) expirePeers(checks peerChecks) {
	for _, key := range checks.removedPending {
		log.Debug("pending peer removed", "remote", key)
	}
	for _, remote := range checks.removed {
		log.Info("peer removed", "remote", remote.String())
		if s.hooks.OnPeerLost != nil {
			s.hooks.OnPeerLost(remote)
		}
	}
	if len(checks.removed) > 0 {
		s.publish(EventPeers, s.PeerInfos())
	}
}

// retryHellos re-sends HELLO to pending peers.
func (s *Server) retryHellos(addresses []*net.UDPAddr) {
	for _, address := range addresses {
		s.sendHello(address, envelope.HELLO)
	}
}

func (s *Server) sendLivenessPings(targets []pingTarget) {
	for _, target := range targets {
		env := envelope.New(envelope.PING)
		env.Timestamp = time.Now().UTC()
		data, err := s.encodeEnvelope(target.addr, env)
		if err != nil {
			log.Error("failed to encode ping", "remote", target.key, "error", err)
			continue
		}
		if _, err := s.Conn.WriteToUDP(data, target.addr); err != nil {
			log.Error("failed to send ping", "remote", target.key, "error", err)
		} else {
			log.Debug("PING sent", "remote", target.key, "missed", target.missed)
		}
	}
}

func (s *Server) newPingJitter() time.Duration {
	if s.jitterMax <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(s.jitterMax) + 1))
}

// sendPing sends a PING envelope with the current timestamp.
func (s *Server) sendPing(remote *net.UDPAddr) error {
	return s.sendPayload(remote, envelope.PING, nil)
}

func formatDuration(duration time.Duration) string {
	return fmt.Sprintf("%d ms", int(duration/time.Millisecond))
}
