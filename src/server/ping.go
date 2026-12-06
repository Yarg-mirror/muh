package server

import (
	"fmt"
	"math/rand/v2"
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
)

// StartPing starts the periodic peer liveness check loop.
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

// peerChecks is the work collected by one liveness scan.
type peerChecks struct {
	pings          []pingTarget
	hellos         []*net.UDPAddr
	removed        []string
	removedPending []string
}

// checkPeers retries the handshake for pending peers, pings live peers that
// missed a full interval, and removes peers idle for more than
// maxIdleIntervals. Removals are published once as a full peer list.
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
	for key, peer := range s.peers {
		if !peer.connected {
			if now.Sub(peer.lastActivity) < helloRetryInterval {
				continue
			}
			if peer.helloRetries >= maxHelloRetries {
				delete(s.peers, key)
				checks.removedPending = append(checks.removedPending, key)
				continue
			}
			peer.helloRetries++
			peer.lastActivity = now
			checks.hellos = append(checks.hellos, peer.addr)
			continue
		}
		missed := int(now.Sub(peer.lastActivity) / interval)
		if missed <= 0 {
			peer.missed = 0
			continue
		}
		if missed > maxIdleIntervals {
			delete(s.peers, key)
			s.connectedCount--
			checks.removed = append(checks.removed, key)
			continue
		}
		if missed > peer.missed {
			if now.Before(peer.lastActivity.Add(interval + peer.pingJitter)) {
				continue
			}
			peer.missed = missed
			recipient := peer.name
			if recipient == "" {
				recipient = key
			}
			checks.pings = append(checks.pings, pingTarget{
				key:       key,
				addr:      peer.addr,
				recipient: recipient,
				missed:    missed,
			})
		}
	}
	s.mu.Unlock()
	return checks
}

// expirePeers logs removals and publishes the remaining list.
func (s *Server) expirePeers(checks peerChecks) {
	for _, key := range checks.removedPending {
		log.Info("pending peer removed", "peer", key)
	}
	for _, key := range checks.removed {
		log.Info("peer removed", "peer", key)
	}
	if len(checks.removed) > 0 {
		s.publish(EventPeers, s.PeerInfos())
	}
}

// retryHellos re-sends HELLO to pending peers.
func (s *Server) retryHellos(addresses []*net.UDPAddr) {
	for _, address := range addresses {
		if err := s.sendHello(address, envelope.HELLO); err != nil {
			log.Error("failed to retry HELLO", "peer", address.String(), "error", err)
		}
	}
}

// sendLivenessPings writes one PING per target.
func (s *Server) sendLivenessPings(targets []pingTarget) {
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
		if _, err := s.Conn.WriteToUDP(data, target.addr); err != nil {
			log.Error("failed to send ping", "peer", target.key, "error", err)
		} else {
			log.Debug("ping sent", "peer", target.key, "missed", target.missed)
		}
	}
}

// newPingJitter returns a random jitter duration up to s.jitterMax.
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

// formatDuration formats a duration as milliseconds string.
func formatDuration(duration time.Duration) string {
	return fmt.Sprintf("%d ms", int(duration/time.Millisecond))
}

// handlePing responds to a PING with a PONG containing the timestamp and peer count.
func (s *Server) handlePing(remote *net.UDPAddr, env *envelope.Envelope) {
	log.Debug("PING received", "remote", remote.String())
	payload, err := envelope.EncodePong(env.Timestamp, s.advertisedPeerCount(remote))
	if err != nil {
		log.Error("failed to encode PONG payload", "remote", remote.String(), "error", err)
		return
	}
	if err := s.sendPayload(remote, envelope.PONG, payload); err != nil {
		log.Error("failed to respond PONG", "remote", remote.String(), "error", err)
	}
}

// handlePong processes a PONG response: updates RTT and peer count, publishes peer change,
// and sends our peer list if the peer has fewer peers.
func (s *Server) handlePong(remote *net.UDPAddr, env *envelope.Envelope) {
	pingTime, peerCount, err := envelope.DecodePong(env.Payload)
	if err != nil {
		log.Warn("invalid PONG payload, ignored", "remote", remote.String(), "error", err)
		return
	}
	peerCount = clampPeerCount(peerCount)
	rtt := time.Since(pingTime)
	var changed PeerInfo
	s.mu.Lock()
	peer, ok := s.peers[remote.String()]
	if ok {
		peer.rtt = rtt
		peer.peerCount = peerCount
		changed = PeerInfo{
			Address:   remote.String(),
			Name:      peer.name,
			Mode:      peer.mode,
			PeerCount: peer.peerCount,
			Latency:   formatDuration(peer.rtt),
		}
	}
	s.mu.Unlock()
	if changed.Address != "" {
		s.publish(EventPeer, changed)
	}
	log.Debug("RTT measured", "remote", remote.String(),
		"rtt", formatDuration(rtt), "peers", peerCount)
	// Share our list only with peers that have strictly fewer peers than us.
	if ok && peerCount < maxPeers && peerCount < s.advertisedPeerCount(remote) {
		if err := s.sendPeers(remote, false); err != nil {
			log.Error("failed to send PEERS", "remote", remote.String(), "error", err)
		}
	}
}
