package server

import (
	"fmt"

	"github.com/kane/uchat/src/log"
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
)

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

// handleReject re-announces this node after a known peer rejected it. The
// cooldown avoids a HELLO burst when several messages are rejected together.
func (s *Server) handleReject(remote *net.UDPAddr, reason string) {
	if reason == envelope.RejectReasonName(envelope.RejectFull) {
		s.dropPeer(remote, reason)
		return
	}
	now := time.Now()
	s.mu.Lock()
	var rejectedPeer *peer
	for _, candidate := range s.peers {
		if candidate.addr.IP.Equal(remote.IP) && candidate.addr.Port == remote.Port {
			rejectedPeer = candidate
			break
		}
	}
	if rejectedPeer == nil {
		s.mu.Unlock()
		log.Debug("REJECT from unknown peer ignored", "remote", remote.String())
		return
	}
	if !rejectedPeer.lastHello.IsZero() && now.Sub(rejectedPeer.lastHello) < helloCooldown {
		s.mu.Unlock()
		log.Debug("reconnect HELLO throttled", "remote", remote.String(),
			"reason", reason)
		return
	}
	rejectedPeer.lastHello = now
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
	targetConnected := false
	for _, peer := range s.peers {
		if peer.connected {
			if peer.addr.IP.Equal(remote.IP) && peer.addr.Port == remote.Port {
				targetConnected = true
				break
			}
		}
	}
	count := s.connectedCount
	if !targetConnected {
		count++
	}
	return count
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

// sendHello sends a HELLO or HELLO_ACK envelope to a remote peer.
func (s *Server) sendHello(remote *net.UDPAddr, typ envelope.EnvelopeType) error {
	payload, err := envelope.EncodeHello(s.mode, s.name, s.advertisedPeerCount(remote))
	if err != nil {
		return fmt.Errorf("encode HELLO payload: %w", err)
	}
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
}
