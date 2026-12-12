package mesh

import (
	"crypto/ed25519"
	"fmt"
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/log"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

func (s *Server) handleHello(remote *net.UDPAddr, env *envelope.Envelope) {
	info := s.learnFromHello(remote, env)
	switch info.outcome {
	case peerOutcomeAdded, peerOutcomeUpdated:
		s.sendHello(remote, envelope.HELLO_ACK)
		s.finishHandshake(remote, info)
	case peerOutcomeRejectedFull:
		// learnPeer already logged the rejection (logPeerChange).
		s.sendReject(remote, envelope.RejectFull)
	}
}

// finishHandshake emits PeerLearned and sends an initial PING to measure
// the peer's RTT, shared by HELLO and HELLO_ACK handling.
func (s *Server) finishHandshake(remote *net.UDPAddr, info helloInfo) {
	if s.hooks.OnPeerLearned != nil {
		fingerprintText := ""
		if !info.fingerprint.IsZero() {
			fingerprintText = info.fingerprint.Hex()
		}
		s.hooks.OnPeerLearned(remote, info.name, fingerprintText)
	}
	s.sendPing(remote)
}

func (s *Server) handleHelloAck(remote *net.UDPAddr, env *envelope.Envelope) {
	info := s.learnFromHello(remote, env)
	if info.outcome != peerOutcomeAdded && info.outcome != peerOutcomeUpdated {
		return
	}
	s.considerObservedEndpoint(info.observed)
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
	if reason == envelope.RejectUnknownSender {
		log.Info("peer refused message, unknown sender", "remote", remote.String())
		if s.hooks.OnReject != nil {
			s.hooks.OnReject(remote, reason)
		}
		return
	}
	s.reconnectWithHello(remote, reasonName)
}

func (s *Server) reconnectWithHello(remote *net.UDPAddr, reasonName string) {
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
	s.sendHello(remote, envelope.HELLO)
}

// claimReconnect stamps lastHello under lock when the cooldown allows a
// reconnect HELLO. Caller must not hold s.mu.
func (s *Server) claimReconnect(remote *net.UDPAddr, now time.Time) (known, throttled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, found := s.peers[endpointKey(remote)]
	if !found {
		return false, false
	}
	if candidate.lastHello.IsZero() || now.Sub(candidate.lastHello) >= helloCooldown {
		candidate.lastHello = now
		return true, false
	}
	return true, true
}

// helloInfo is the identity carried by a HELLO or HELLO_ACK.
type helloInfo struct {
	name        string
	mode        NodeMode
	peerCount   int
	observed    string
	fingerprint identity.Fingerprint
	outcome     peerOutcome
}

func (s *Server) learnFromHello(remote *net.UDPAddr, env *envelope.Envelope) helloInfo {
	name := env.Sender
	helloMode, helloName, peerCount, pubKey, observed, err := envelope.DecodeHello(env.Payload)
	if err != nil {
		log.Warn("invalid HELLO payload", "remote", remote.String(), "error", err)
		return helloInfo{name: name}
	}
	if helloName != "" {
		name = helloName
	}
	fingerprint := helloFingerprint(pubKey)
	return helloInfo{
		name:        name,
		mode:        helloMode,
		peerCount:   peerCount,
		observed:    observed,
		fingerprint: fingerprint,
		outcome:     s.learnPeer(remote, name, helloMode, peerCount, pubKey),
	}
}

func helloFingerprint(pubKey []byte) identity.Fingerprint {
	if len(pubKey) == ed25519.PublicKeySize {
		return identity.FingerprintOf(ed25519.PublicKey(pubKey))
	}
	return identity.Fingerprint{}
}

// advertisedPeerCount counts this node's peers for a HELLO/HELLO_ACK to
// remote; a still-handshaking target counts as one, matching the exchange.
func (s *Server) advertisedPeerCount(remote *net.UDPAddr) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	count := 0
	targetConnected := false
	for _, peer := range s.peers {
		if !peer.connected {
			continue
		}
		count++
		if sameEndpoint(peer.addr, remote) {
			targetConnected = true
		}
	}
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
	s.sendPayload(remote, envelope.REJECT, payload)
}

// SendReject tells a peer why an envelope was refused. It is exported
// for the messaging layer (unknown sender without storage).
func (s *Server) SendReject(remote *net.UDPAddr, reason uint8) {
	s.sendReject(remote, reason)
}

// sendHello sends a HELLO or HELLO_ACK envelope to a remote peer.
func (s *Server) sendHello(remote *net.UDPAddr, typ envelope.EnvelopeType) error {
	var pubKey []byte
	if s.identity != nil {
		pubKey = s.identity.PublicKey()
	}
	observed := ""
	if typ == envelope.HELLO_ACK && pubKey != nil {
		observed = observedText(remote)
	}
	payload, err := envelope.EncodeHelloObserved(s.mode, s.name, s.advertisedPeerCount(remote), pubKey, observed)
	if err != nil {
		return fmt.Errorf("encode HELLO payload: %w", err)
	}
	return s.sendPayload(remote, typ, payload)
}
