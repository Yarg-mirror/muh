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
// validateUserBinding vérifie la signature du binding et refuse les clés
// égales à celles de ce nœud.
func (s *Server) validateUserBinding(remote *net.UDPAddr, binding envelope.UserBinding) bool {
	if !s.verifyUserBindingSignature(binding) {
		log.Warn("invalid USER_BINDING signature", "remote", remote.String())
		return false
	}
	ownTransport := s.OwnPublicKey()
	if len(ownTransport) > 0 && ed25519.PublicKey(binding.TransportPub).Equal(ed25519.PublicKey(ownTransport)) {
		log.Warn("binding transport key equals own transport key", "remote", remote.String())
		return false
	}
	ownUser := s.UserPublicKey()
	if ownUser != nil && ed25519.PublicKey(binding.UserPub).Equal(ownUser) {
		log.Warn("binding user key equals own user key", "remote", remote.String())
		return false
	}
	return true
}

func (s *Server) handleUserBinding(remote *net.UDPAddr, env *envelope.Envelope, binding envelope.UserBinding) {
	if !s.validateUserBinding(remote, binding) {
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
	s.notifyPeerBound(remote, binding.UserPub)
}

// notifyPeerBound réveille le messaging : rejeu des messages en attente
// et des échecs rejouables vers ce fingerprint utilisateur (nœud qui se
// déverrouille après un redémarrage).
func (s *Server) notifyPeerBound(remote *net.UDPAddr, userPub ed25519.PublicKey) {
	if s.hooks.OnPeerBound != nil {
		s.hooks.OnPeerBound(remote, FingerprintHex(userPub))
	}
}

// applyUserBindingLocked applies a validated binding under s.mu.
// Returns whether the peer was rotated/created and whether the state
// change was accepted (ok=false means contradictory or slots full).
func (s *Server) applyUserBindingLocked(remote *net.UDPAddr, key netip.AddrPort, binding envelope.UserBinding) (rotated, created, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	knownPeer, exists := s.peers[key]
	if !s.bindingAdmissibleLocked(remote, knownPeer, exists, binding) {
		return false, false, false
	}
	rotated = s.rotatePeerBindingLocked(key, knownPeer, exists, binding)
	created = s.createPeerFromBindingLocked(remote, key, exists, binding)
	peer := s.peers[key]
	peer.userPubKey = ed25519.PublicKey(binding.UserPub)
	s.demoteOtherUserBindingsLocked(key, peer)
	s.indexUserFingerprintLocked(key, peer)
	s.indexPeerLocked(key, peer)
	return rotated, created, true
}

// bindingAdmissibleLocked refuse un binding contradictoire ou un pair
// quand les slots sont pleins. Caller must hold s.mu.
func (s *Server) bindingAdmissibleLocked(remote *net.UDPAddr, knownPeer *peer,
	exists bool, binding envelope.UserBinding) bool {
	if exists && knownPeer.userPubKey != nil &&
		!ed25519.PublicKey(binding.UserPub).Equal(knownPeer.userPubKey) {
		log.Warn("contradictory binding for existing peer", "remote", remote.String())
		return false
	}
	if !exists && len(s.peers) >= maxPeers {
		log.Warn("peer slots full, rejecting USER_BINDING", "remote", remote.String())
		return false
	}
	return true
}

// rotatePeerBindingLocked remplace la clé transport d'un pair existant
// quand le binding en annonce une nouvelle, et déindexe l'ancienne.
func (s *Server) rotatePeerBindingLocked(key netip.AddrPort, knownPeer *peer,
	exists bool, binding envelope.UserBinding) bool {
	if !exists || knownPeer.pubKey == nil ||
		ed25519.PublicKey(binding.TransportPub).Equal(knownPeer.pubKey) {
		return false
	}
	s.unindexTransportFingerprintLocked(key, knownPeer)
	knownPeer.pubKey = ed25519.PublicKey(binding.TransportPub)
	return true
}

// createPeerFromBindingLocked crée l'entrée de pair si le binding arrive
// d'une adresse encore inconnue.
func (s *Server) createPeerFromBindingLocked(remote *net.UDPAddr, key netip.AddrPort,
	exists bool, binding envelope.UserBinding) bool {
	if exists {
		return false
	}
	s.createPeerLocked(remote, ed25519.PublicKey(binding.TransportPub), remote.String(), ModeUnknown)
	return true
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
