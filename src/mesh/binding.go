package mesh

import (
	"crypto/ed25519"
	"net"
	"net/netip"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
)

// handleUserBinding establishes or rotates a USER_BINDING
// received from a given address. The binding is auto-carrier:
// it does not require a prior HELLO handshake.
func (s *Server) handleUserBinding(remote *net.UDPAddr, env *envelope.Envelope, binding envelope.UserBinding) {
	if !s.verifyUserBindingSignature(binding) {
		log.Warn("invalid USER_BINDING signature", "remote", remote.String())
		return
	}

	ownTransportKey := s.OwnPublicKey()
	if len(ownTransportKey) > 0 && ed25519.PublicKey(binding.TransportPub).Equal(ed25519.PublicKey(ownTransportKey)) {
		log.Warn("binding transport key equals own transport key", "remote", remote.String())
		return
	}

	ownUserKey := s.UserPublicKey()
	if ownUserKey != nil && ed25519.PublicKey(binding.UserPub).Equal(ownUserKey) {
		log.Warn("binding user key equals own user key", "remote", remote.String())
		return
	}

	key := endpointKey(remote)

	rotated, created, ok := s.applyUserBindingLocked(remote, key, binding)
	if !ok {
		return
	}

	if rotated || created {
		s.sendHello(remote, envelope.HELLO_ACK)
	}
	// Toute liaison valide réveille le messaging : rejeu des messages en
	// attente et des échecs rejouables vers ce fingerprint utilisateur
	// (cas d'un nœud qui se déverrouille après un redémarrage).
	if s.hooks.OnPeerBound != nil {
		s.hooks.OnPeerBound(remote, FingerprintHex(binding.UserPub))
	}
}

// applyUserBindingLocked applies a validated binding under s.mu.
// Returns whether the peer was rotated/created and whether the state
// change was accepted (ok=false means contradictory or slots full).
func (s *Server) applyUserBindingLocked(remote *net.UDPAddr, key netip.AddrPort, binding envelope.UserBinding) (rotated, created, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	knownPeer, exists := s.peers[key]
	if exists && knownPeer.userPubKey != nil && !ed25519.PublicKey(binding.UserPub).Equal(knownPeer.userPubKey) {
		log.Warn("contradictory binding for existing peer", "remote", remote.String())
		return false, false, false
	}

	if exists && knownPeer.pubKey != nil && !ed25519.PublicKey(binding.TransportPub).Equal(knownPeer.pubKey) {
		rotated = true
		s.unindexTransportFingerprintLocked(key, knownPeer)
		knownPeer.pubKey = ed25519.PublicKey(binding.TransportPub)
	}

	if !exists && len(s.peers) >= maxPeers {
		log.Warn("peer slots full, rejecting USER_BINDING", "remote", remote.String())
		return false, false, false
	}
	if !exists {
		s.createPeerLocked(remote, ed25519.PublicKey(binding.TransportPub), remote.String(), ModeUnknown)
		created = true
	}

	peer := s.peers[key]
	peer.userPubKey = ed25519.PublicKey(binding.UserPub)
	s.demoteOtherUserBindingsLocked(key, peer)
	s.indexUserFingerprintLocked(key, peer)
	s.indexPeerLocked(key, peer)
	return rotated, created, true
}

// demoteOtherUserBindingsLocked unbinds (mono-session) any other peer
// currently linked to the same user fingerprint. Caller must hold s.mu.
func (s *Server) demoteOtherUserBindingsLocked(keepKey netip.AddrPort, keepPeer *peer) {
	if keepPeer.userPubKey == nil || len(s.peers) == 0 {
		return
	}
	keepFP := identity.FingerprintOf(keepPeer.userPubKey)
	for peerKey, other := range s.peers {
		if peerKey == keepKey || other.userPubKey == nil {
			continue
		}
		if identity.FingerprintOf(other.userPubKey) != keepFP {
			continue
		}
		s.unindexUserFingerprintLocked(peerKey, other)
		other.userPubKey = nil
	}
}

// verifyUserBindingSignature checks the cryptographic validity of a USER_BINDING
// payload. It verifies that the user signature matches the message
// UserBindingMessage(UserPub, TransportPub).
func (s *Server) verifyUserBindingSignature(binding envelope.UserBinding) bool {
	if len(binding.UserPub) != ed25519.PublicKeySize || len(binding.UserSig) != ed25519.SignatureSize {
		return false
	}
	msg := envelope.UserBindingMessage(binding.UserPub, binding.TransportPub)
	return identity.Verify(ed25519.PublicKey(binding.UserPub), msg, binding.UserSig)
}

// UserPublicKey returns the user's public key (clone), nil if not set.
func (s *Server) UserPublicKey() ed25519.PublicKey {
	s.userMu.RLock()
	defer s.userMu.RUnlock()
	if s.userIdentity == nil {
		return nil
	}
	return s.userIdentity.PublicKey()
}

// UserPublicKeyByAddr returns the user's public key for the given peer
// if linked, otherwise nil and false.
func (s *Server) UserPublicKeyByAddr(remote *net.UDPAddr) (ed25519.PublicKey, bool) {
	pub := s.UserPublicKey()
	if pub == nil {
		return nil, false
	}
	return pub, true
}

// unindexTransportFingerprintLocked removes the old transport key directory
// entry and user key entry when rotating. Caller must hold s.mu.
func (s *Server) unindexTransportFingerprintLocked(key netip.AddrPort, knownPeer *peer) {
	if knownPeer.pubKey == nil || s.directory == nil {
		return
	}
	fingerprint := identity.FingerprintOf(knownPeer.pubKey)
	if s.directory[fingerprint] == key {
		delete(s.directory, fingerprint)
	}
}

// indexUserFingerprintLocked indexes the user's pubkey in the directory.
// Only indexes if userPubKey is set. Caller must hold s.mu.
func (s *Server) indexUserFingerprintLocked(key netip.AddrPort, peer *peer) {
	if peer.userPubKey == nil {
		return
	}
	if s.directory == nil {
		s.directory = make(map[identity.Fingerprint]netip.AddrPort)
	}
	fingerprint := identity.FingerprintOf(peer.userPubKey)
	s.directory[fingerprint] = key
	s.forgetSearchLocked(fingerprint)
}

// unindexUserFingerprintLocked removes the user key directory entry only
// if it still points to key. Caller must hold s.mu.
func (s *Server) unindexUserFingerprintLocked(key netip.AddrPort, peer *peer) {
	if peer.userPubKey == nil || s.directory == nil {
		return
	}
	fingerprint := identity.FingerprintOf(peer.userPubKey)
	if s.directory[fingerprint] == key {
		delete(s.directory, fingerprint)
	}
}

func (s *Server) createPeerLocked(remote *net.UDPAddr, pubKey ed25519.PublicKey, name string, mode NodeMode) {
	key := endpointKey(remote)
	s.peers[key] = &peer{
		addr:         remote,
		name:         name,
		mode:         mode,
		pubKey:       pubKey,
		userPubKey:   nil,
		peerCount:    0,
		connected:    true,
		lastActivity: time.Now(),
		lastHello:    time.Time{},
		helloRetries: 1,
		pingJitter:   time.Second,
		missed:       0,
		rtt:          0,
	}
}
