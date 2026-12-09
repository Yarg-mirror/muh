package server

import (
	"fmt"

	"net"
	"time"

	"github.com/kane/uchat/src/log"

	"github.com/kane/uchat/src/envelope"
)

func (s *Server) handleHello(remote *net.UDPAddr, env *envelope.Envelope) {
	info := s.learnFromHello(remote, env)
	log.Debug("HELLO received", "remote", remote.String(), "name", info.name,
		"mode", info.mode, "peers", info.peerCount)
	if !info.accepted {
		if s.peerSlotsFull() {
			log.Info("HELLO rejected, peer list full",
				"remote", remote.String(), "name", info.name, "mode", info.mode)
			s.sendReject(remote, envelope.RejectFull)
		} else {
			log.Warn("HELLO rejected", "remote", remote.String(),
				"name", info.name, "mode", info.mode)
		}
		return
	}
	if err := s.sendHello(remote, envelope.HELLO_ACK); err != nil {
		log.Error("failed to respond HELLO_ACK", "remote", remote.String(), "error", err)
	}
	s.finishHandshake(remote, info)
}

// finishHandshake replays pending messages and sends an initial PING to
// measure the peer's RTT, shared by HELLO and HELLO_ACK handling.
func (s *Server) finishHandshake(remote *net.UDPAddr, info helloInfo) {
	s.resendPending(remote, info.name)
	if err := s.sendPing(remote); err != nil {
		log.Error("failed to send initial PING", "remote", remote.String(), "error", err)
	}
}

func (s *Server) handleHelloAck(remote *net.UDPAddr, env *envelope.Envelope) {
	info := s.learnFromHello(remote, env)
	log.Debug("HELLO_ACK received", "remote", remote.String(),
		"name", info.name, "mode", info.mode, "peers", info.peerCount)
	if !info.accepted {
		return
	}
	s.finishHandshake(remote, info)
}

// handleReject re-announces this node after a known peer rejected it. The
// cooldown avoids a HELLO burst when several messages are rejected together.
func (s *Server) handleReject(remote *net.UDPAddr, reason uint8) {
	reasonName := envelope.RejectReasonName(reason)
	if reason == envelope.RejectFull {
		s.dropPeer(remote, reasonName)
		return
	}
	known, throttled := s.claimReconnect(remote, time.Now())
	switch {
	case !known:
		log.Debug("REJECT from unknown peer ignored", "remote", remote.String())
		return
	case throttled:
		log.Debug("reconnect HELLO throttled", "remote", remote.String(),
			"reason", reasonName)
		return
	}
	log.Info("REJECT received, reconnecting with HELLO",
		"remote", remote.String(), "reason", reasonName)
	if err := s.sendHello(remote, envelope.HELLO); err != nil {
		log.Error("failed to send reconnect HELLO",
			"remote", remote.String(), "error", err)
	}
}

// claimReconnect stamps lastHello under lock when the cooldown allows a
// reconnect HELLO. Caller must not hold s.mu.
func (s *Server) claimReconnect(remote *net.UDPAddr, now time.Time) (known, throttled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, candidate := range s.peers {
		if !sameEndpoint(candidate.addr, remote) {
			continue
		}
		if !candidate.lastHello.IsZero() && now.Sub(candidate.lastHello) < helloCooldown {
			return true, true
		}
		candidate.lastHello = now
		return true, false
	}
	return false, false
}

// helloInfo is the identity carried by a HELLO or HELLO_ACK.
type helloInfo struct {
	name      string
	mode      string
	peerCount int
	accepted  bool
}

func (s *Server) learnFromHello(remote *net.UDPAddr, env *envelope.Envelope) helloInfo {
	name := env.Sender
	helloMode, helloName, peerCount, err := envelope.DecodeHello(env.Payload)
	if err != nil {
		log.Warn("invalid HELLO payload", "remote", remote.String(), "error", err)
		return helloInfo{name: name}
	}
	if helloName != "" {
		name = helloName
	}
	return helloInfo{
		name:      name,
		mode:      helloMode,
		peerCount: peerCount,
		accepted:  s.learnPeer(remote, name, helloMode, peerCount),
	}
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
			if sameEndpoint(peer.addr, remote) {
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
	if err := s.sendPayload(remote, envelope.REJECT, payload); err != nil {
		log.Error("failed to send REJECT", "remote", remote.String(), "error", err)
	}
}

// sendHello sends a HELLO or HELLO_ACK envelope to a remote peer.
func (s *Server) sendHello(remote *net.UDPAddr, typ envelope.EnvelopeType) error {
	payload, err := envelope.EncodeHello(s.mode, s.name, s.advertisedPeerCount(remote))
	if err != nil {
		return fmt.Errorf("encode HELLO payload: %w", err)
	}
	return s.sendPayload(remote, typ, payload)
}
