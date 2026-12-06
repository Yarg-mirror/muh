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
	for key, peer := range s.peers {
		if !peer.connected {
			if now.Sub(peer.lastActivity) < helloRetryInterval {
				continue
			}
			if peer.helloRetries >= maxHelloRetries {
				delete(s.peers, key)
				removedPending = append(removedPending, key)
				continue
			}
			peer.helloRetries++
			peer.lastActivity = now
			hellos = append(hellos, peer.addr)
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
			removed = append(removed, key)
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
			pings = append(pings, pingTarget{
				key:       key,
				addr:      peer.addr,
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

// newPingJitter returns a random jitter duration up to s.jitterMax.
func (s *Server) newPingJitter() time.Duration {
	if s.jitterMax <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(s.jitterMax) + 1))
}

// sendPing sends a PING envelope with the current timestamp.
func (s *Server) sendPing(remote *net.UDPAddr) error {
	env := envelope.New(envelope.PING)
	env.Timestamp = time.Now().UTC()
	return s.send(remote, env)
}

// formatDuration formats a duration as milliseconds string.
func formatDuration(duration time.Duration) string {
	return fmt.Sprintf("%d ms", int(duration/time.Millisecond))
}
