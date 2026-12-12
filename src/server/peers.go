package server

import (
	"bytes"
	"crypto/ed25519"
	"fmt"
	"net"
	"sort"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
)

// clampPeerCount bounds a peer count advertised by the network.
func clampPeerCount(count int) int {
	if count < 0 {
		return 0
	}
	if count > maxPeers {
		return maxPeers
	}
	return count
}

// peerInfo builds the published PeerInfo for a peer. includeLatency controls
// the Latency field: callers that never measured RTT omit it (empty string),
// exactly as before.
func peerInfo(address string, peer *peer, includeLatency bool) PeerInfo {
	info := PeerInfo{
		Address:   address,
		Name:      peer.name,
		Mode:      peer.mode,
		PeerCount: peer.peerCount,
	}
	if peer.hasPubKey {
		info.ID = fmt.Sprintf("%x", identity.Fingerprint(ed25519.PublicKey(peer.pubKey[:])))
	}
	if includeLatency {
		info.Latency = formatDuration(peer.rtt)
	}
	return info
}

// peerByAddrLocked finds a peer by endpoint. Caller must hold s.mu
// (read or write).
// Keys are addr.String() at insert, but endpoint equality is IP+port, so a
// differently-spelled address for the same endpoint still matches.
func (s *Server) peerByAddrLocked(addr *net.UDPAddr) (string, *peer) {
	for key, candidate := range s.peers {
		if sameEndpoint(candidate.addr, addr) {
			return key, candidate
		}
	}
	return "", nil
}

// setPeerCount stores the peer count advertised by remote and publishes the
// change when it differs.
func (s *Server) setPeerCount(remote *net.UDPAddr, count int) {
	count = clampPeerCount(count)
	var changed PeerInfo
	s.mu.Lock()
	if peer, ok := s.peers[remote.String()]; ok && peer.peerCount != count {
		peer.peerCount = count
		changed = peerInfo(remote.String(), peer, true)
	}
	s.mu.Unlock()
	if changed.Address != "" {
		s.publish(EventPeer, changed)
	}
}

// hasPeer reports whether addr is already known, pending or connected.
func (s *Server) hasPeer(addr *net.UDPAddr) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, peer := s.peerByAddrLocked(addr)
	return peer != nil
}

// peerSlotsFull reports whether the peer map has reached maxPeers.
func (s *Server) peerSlotsFull() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.peers) >= maxPeers
}

// peerUpdate is the result of upserting a peer.
type peerUpdate struct {
	key      string
	found    bool
	added    bool
	changed  PeerInfo
	rejected bool
}

// learnPeer adds or updates a peer from HELLO/HELLO_ACK info.
func (s *Server) learnPeer(addr *net.UDPAddr, name, mode string, peerCount int, pubKey []byte) bool {
	update := s.upsertPeer(addr, name, mode, peerCount, pubKey)
	s.logPeerChange(update, name, mode, peerCount, addr)
	s.publishPeerChange(update)
	return update.found
}

// validatePeerUpdate reports whether presented identity fields may
// proceed: an empty name+mode pair is a no-op, a bad name is rejected.
func validatePeerUpdate(addr *net.UDPAddr, name, mode string) bool {
	if name == "" && mode == "" {
		return false
	}
	if name != "" {
		if err := ValidateName(name); err != nil {
			log.Warn("invalid peer name", "remote", addr.String(), "error", err)
			return false
		}
	}
	return true
}

// upsertPeer updates an existing peer or adds a new one. A presented
// pubKey differing from the learned one rejects the update (TOFU).
func (s *Server) upsertPeer(addr *net.UDPAddr, name, mode string, peerCount int, pubKey []byte) peerUpdate {
	peerCount = clampPeerCount(peerCount)
	if !validatePeerUpdate(addr, name, mode) {
		return peerUpdate{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	update := s.updateExistingPeerLocked(addr, name, mode, peerCount, now, pubKey)
	if update.found || update.rejected {
		return update
	}
	return s.addNewPeerLocked(addr, name, mode, peerCount, now, pubKey)
}

// updateExistingPeerLocked updates a peer that already exists in the map.
// Caller must hold s.mu.
func (s *Server) updateExistingPeerLocked(addr *net.UDPAddr, name, mode string, peerCount int, now time.Time, pubKey []byte) peerUpdate {
	key, peer := s.peerByAddrLocked(addr)
	if peer == nil {
		return peerUpdate{}
	}
	return s.updatePeerFieldsLocked(key, peer, name, mode, peerCount, now, pubKey)
}

// applyPeerFieldUpdates updates the mutable fields of a peer.
// Caller must hold s.mu.
func applyPeerFieldUpdates(peer *peer, name, mode string, peerCount int, now time.Time, jitter time.Duration) {
	if name != "" {
		peer.name = name
	}
	if mode != "" {
		peer.mode = mode
	}
	peer.peerCount = peerCount
	peer.connected = true
	peer.helloRetries = 0
	peer.lastActivity = now
	peer.missed = 0
	peer.pingJitter = jitter
}

// computePeerInfoChange returns a PeerInfo if any relevant field changed
// or the peer was newly connected. Returns nil if no change.
func computePeerInfoChange(peerAddr string, oldName, oldMode string, oldCount int, wasConnected bool, peer *peer) *PeerInfo {
	if oldName != peer.name || oldMode != peer.mode ||
		oldCount != peer.peerCount || !wasConnected {
		info := peerInfo(peerAddr, peer, false)
		return &info
	}
	return nil
}

// learnPeerPubKeyLocked learns or validates the peer public key under
// TOFU: a differing key rejects the update entirely. Caller must hold s.mu.
func learnPeerPubKeyLocked(peerAddr string, peer *peer, pubKey []byte) (pubLearned, rejected bool) {
	if peer.hasPubKey {
		if len(pubKey) == ed25519.PublicKeySize && !bytes.Equal(peer.pubKey[:], pubKey) {
			log.Warn("HELLO rejected: peer public key changed", "remote", peerAddr)
			return false, true
		}
		return false, false
	}
	if len(pubKey) == ed25519.PublicKeySize {
		copy(peer.pubKey[:], pubKey)
		peer.hasPubKey = true
		return true, false
	}
	return false, false
}

// buildPeerUpdateAfterFields builds the peerUpdate once fields are
// applied, and maintains the connected counter. Caller must hold s.mu.
func (s *Server) buildPeerUpdateAfterFields(peerAddr string, peer *peer, oldName, oldMode string, oldCount int, wasConnected, pubLearned bool) peerUpdate {
	update := peerUpdate{
		key:   peerAddr,
		found: true,
	}
	if changed := computePeerInfoChange(peerAddr, oldName, oldMode, oldCount, wasConnected, peer); changed != nil {
		update.changed = *changed
	}
	if pubLearned {
		update.changed = peerInfo(peerAddr, peer, false)
	}
	if !wasConnected {
		s.connectedCount++
	}
	return update
}

// updatePeerFieldsLocked updates the fields of an existing peer.
// Caller must hold s.mu. A pubKey differing from the learned one rejects
// the update entirely (TOFU): no field is touched.
func (s *Server) updatePeerFieldsLocked(peerAddr string, peer *peer, name, mode string, peerCount int, now time.Time, pubKey []byte) peerUpdate {
	pubLearned, rejected := learnPeerPubKeyLocked(peerAddr, peer, pubKey)
	if rejected {
		return peerUpdate{key: peerAddr, rejected: true}
	}
	oldName, oldMode, oldCount := peer.name, peer.mode, peer.peerCount
	wasConnected := peer.connected
	applyPeerFieldUpdates(peer, name, mode, peerCount, now, s.newPingJitter())
	return s.buildPeerUpdateAfterFields(peerAddr, peer, oldName, oldMode, oldCount, wasConnected, pubLearned)
}

// createPeerLocked allocates and initializes a new peer struct.
// Caller must hold s.mu.
func createPeerLocked(addr *net.UDPAddr, name, mode string, peerCount int, now time.Time, jitter time.Duration, pubKey []byte) *peer {
	copied := &net.UDPAddr{
		IP:   append(net.IP(nil), addr.IP...),
		Port: addr.Port,
		Zone: addr.Zone,
	}
	created := &peer{
		addr:         copied,
		name:         name,
		mode:         mode,
		peerCount:    peerCount,
		connected:    true,
		lastActivity: now,
		pingJitter:   jitter,
	}
	attachPeerPubKey(created, pubKey)
	return created
}

// attachPeerPubKey copies a presented public key into a new peer.
func attachPeerPubKey(created *peer, pubKey []byte) {
	if len(pubKey) == ed25519.PublicKeySize {
		copy(created.pubKey[:], pubKey)
		created.hasPubKey = true
	}
}

// registerNewPeerLocked inserts a new peer into the map and
// increments the counter.
// Caller must hold s.mu.
func (s *Server) registerNewPeerLocked(key string, peer *peer) peerUpdate {
	s.peers[key] = peer
	s.connectedCount++
	return peerUpdate{
		key:     key,
		found:   true,
		added:   true,
		changed: peerInfo(key, peer, false),
	}
}

// addNewPeerLocked adds a new peer to the map.
// Caller must hold s.mu.
func (s *Server) addNewPeerLocked(addr *net.UDPAddr, name, mode string, peerCount int, now time.Time, pubKey []byte) peerUpdate {
	if name == "" || len(s.peers) >= maxPeers {
		return peerUpdate{}
	}
	key := addr.String()
	jitter := s.newPingJitter()
	peer := createPeerLocked(addr, name, mode, peerCount, now, jitter, pubKey)
	return s.registerNewPeerLocked(key, peer)
}

// logPeerChange logs peer addition or identification.
func (s *Server) logPeerChange(update peerUpdate, name, mode string, peerCount int, addr *net.UDPAddr) {
	switch {
	case update.added:
		log.Info("peer discovered by HELLO", "remote", update.key, "name", name,
			"mode", mode, "peers", peerCount)
	case update.found:
		log.Debug("peer identified", "remote", update.key, "name", name,
			"mode", mode, "peers", peerCount)
	default:
		log.Warn("HELLO ignored", "remote", addr.String(), "name", name, "mode", mode,
			"peers", peerCount)
	}
}

// publishPeerChange publishes peer event if needed.
func (s *Server) publishPeerChange(update peerUpdate) {
	if update.found && (update.added || update.changed.Address != "") {
		s.publish(EventPeer, update.changed)
	}
}

// removePeerLocked finds and removes a peer, returning its key and
// whether it was connected.
// Caller must hold s.mu.
func (s *Server) removePeerLocked(remote *net.UDPAddr) (string, bool) {
	key, peer := s.peerByAddrLocked(remote)
	if peer == nil {
		return "", false
	}
	delete(s.peers, key)
	if peer.connected {
		s.connectedCount--
	}
	return key, peer.connected
}

// dropPeer removes a peer and publishes the remaining list when it was
// connected. Pending peers are invisible and only stop being retried.
func (s *Server) dropPeer(remote *net.UDPAddr, reason string) {
	s.mu.Lock()
	key, connected := s.removePeerLocked(remote)
	s.mu.Unlock()
	if key == "" {
		return
	}
	log.Info("peer dropped", "remote", key, "reason", reason)
	if connected {
		s.publish(EventPeers, s.PeerInfos())
	}
}

// touchPeer refreshes liveness for a known peer. allowPending selects whether
// a peer that has not completed the handshake may talk to us. It reports
// whether the peer exists and whether the envelope was accepted.
func (s *Server) touchPeer(addr *net.UDPAddr, allowPending bool) (known, accepted bool) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	_, peer := s.peerByAddrLocked(addr)
	if peer == nil {
		return false, false
	}
	if !peer.connected && !allowPending {
		return true, false
	}
	peer.lastActivity = now
	peer.missed = 0
	peer.pingJitter = s.newPingJitter()
	return true, true
}

// peerLabel returns the known name for address, or address when unknown.
// It is used for stored message authors, not for log labels.
func (s *Server) peerLabel(address string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// Map keys are addr.String() at every insert site, so lookup suffices.
	if peer, ok := s.peers[address]; ok && peer.name != "" {
		return peer.name
	}
	return address
}

// collectConnectedPeerAddrsLocked returns sorted addresses of connected peers.
// Caller must hold s.mu.RLock.
func (s *Server) collectConnectedPeerAddrsLocked() []string {
	addrs := make([]string, 0, len(s.peers))
	for addr, peer := range s.peers {
		if peer.connected {
			addrs = append(addrs, addr)
		}
	}
	sort.Slice(addrs, func(i, j int) bool {
		firstPeer, secondPeer := s.peers[addrs[i]], s.peers[addrs[j]]
		if firstPeer.addr.Port != secondPeer.addr.Port {
			return firstPeer.addr.Port < secondPeer.addr.Port
		}
		return addrs[i] < addrs[j]
	})
	return addrs
}

// buildPeerInfosLocked builds PeerInfo slice from sorted addresses.
// Caller must hold s.mu.RLock.
func (s *Server) buildPeerInfosLocked(addrs []string) []PeerInfo {
	out := make([]PeerInfo, 0, len(addrs))
	for _, addr := range addrs {
		peer := s.peers[addr]
		out = append(out, peerInfo(addr, peer, true))
	}
	return out
}

// PeerInfos returns peer addresses with the identity reported by HELLO.
func (s *Server) PeerInfos() []PeerInfo {
	s.mu.RLock()
	addrs := s.collectConnectedPeerAddrsLocked()
	out := s.buildPeerInfosLocked(addrs)
	s.mu.RUnlock()
	return out
}
