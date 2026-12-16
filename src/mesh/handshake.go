package mesh

import (
	"crypto/ed25519"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/Yarg-mirror/muh/src/log"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

func (s *Server) handleHello(remote *net.UDPAddr, body *envelope.HelloBody) {
	info := s.learnFromHello(remote, body)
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
	fingerprintText := ""
	if !info.fingerprint.IsZero() {
		fingerprintText = info.fingerprint.Hex()
	}
	if s.hooks.OnPeerLearned != nil {
		s.hooks.OnPeerLearned(remote, info.name, fingerprintText)
	}
	s.SendUserBindingTo(remote)
	s.sendPing(remote)
}

func (s *Server) handleHelloAck(remote *net.UDPAddr, body *envelope.HelloBody) {
	info := s.learnFromHello(remote, body)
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
	if reason != envelope.RejectUnknownSender &&
		reason != envelope.RejectContactRefused {
		s.reconnectWithHello(remote, reasonName)
		return
	}
	log.Info("peer rejected envelope", "remote", remote.String(),
		"reason", reasonName)
	if s.hooks.OnReject != nil {
		s.hooks.OnReject(remote, reason)
	}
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
	candidates  []netip.AddrPort
	fingerprint identity.Fingerprint
	outcome     peerOutcome
}

func (s *Server) learnFromHello(remote *net.UDPAddr, body *envelope.HelloBody) helloInfo {
	name := s.peerLabel(remote.String())
	if body.Name != "" {
		name = body.Name
	}
	info := helloInfo{
		name:        name,
		mode:        body.Mode,
		peerCount:   body.PeerCount,
		observed:    body.Observed,
		candidates:  body.Candidates,
		fingerprint: helloFingerprint(body.PubKey),
		outcome:     s.learnPeer(remote, name, body.Mode, body.PeerCount, body.PubKey),
	}
	if info.outcome == peerOutcomeAdded || info.outcome == peerOutcomeUpdated {
		s.learnHelloCandidates(remote, info.candidates)
	}
	return info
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
	payload, err := s.helloPayload(remote, typ)
	if err != nil {
		return err
	}
	if err := s.sendPayload(remote, typ, payload); err != nil {
		return err
	}
	// Le binding accompagne chaque HELLO sortant : après un redémarrage,
	// le pair rejette le HELLO par TOFU et le binding reste indispensable.
	s.SendUserBindingTo(remote)
	return nil
}

// helloPayload assemble le payload HELLO observé (endpoint vu + candidats).
func (s *Server) helloPayload(remote *net.UDPAddr, typ envelope.EnvelopeType) ([]byte, error) {
	var pubKey []byte
	if s.identity != nil {
		pubKey = s.identity.PublicKey()
	}
	observed := ""
	if typ == envelope.HELLO_ACK && pubKey != nil {
		observed = observedText(remote)
	}
	candidates := s.helloCandidates(observed, pubKey)
	payload, err := envelope.EncodeHelloObserved(s.mode, s.Name(), s.advertisedPeerCount(remote), pubKey, observed, candidates)
	if err != nil {
		return nil, fmt.Errorf("encode HELLO payload: %w", err)
	}
	return payload, nil
}

// helloCandidates retourne les candidats LAN bornés à l'observed, vide
// sans clé publique.
func (s *Server) helloCandidates(observed string, pubKey []byte) []netip.AddrPort {
	if pubKey == nil {
		return nil
	}
	return envelope.FitLanCandidates(observed, s.ownLanCandidates())
}
