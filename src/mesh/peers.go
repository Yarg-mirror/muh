package mesh

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
)

func clampPeerCount(count int) int {
	if count < 0 {
		return 0
	}
	if count > maxPeers {
		return maxPeers
	}
	return count
}

// peerInfo builds the published PeerInfo. includeLatency=false omits
// Latency (empty), for callers that never measured RTT.
func peerInfo(address string, peer *peer, includeLatency bool) PeerInfo {
	info := PeerInfo{
		Address:   address,
		Name:      peer.name,
		Mode:      peer.mode.String(),
		PeerCount: peer.peerCount,
	}
	if peer.pubKey != nil {
		info.ID = fmt.Sprintf("%x", identity.FingerprintOf(peer.pubKey))
	}
	if includeLatency {
		info.Latency = formatDuration(peer.rtt)
	}
	return info
}

// peerByAddrLocked finds a peer by canonical endpoint key. Caller
// must hold s.mu (read or write).
func (s *Server) peerByAddrLocked(addr *net.UDPAddr) (netip.AddrPort, *peer) {
	key := endpointKey(addr)
	return key, s.peers[key]
}

// setPeerCount stores the peer count advertised by remote and publishes the
// change when it differs.
func (s *Server) setPeerCount(remote *net.UDPAddr, count int) {
	count = clampPeerCount(count)
	var changed PeerInfo
	s.mu.Lock()
	if peer, ok := s.peers[endpointKey(remote)]; ok && peer.peerCount != count {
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

func (s *Server) peerSlotsFull() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.peers) >= maxPeers
}

// peerOutcome is the closed result of upserting a peer. None is the
// internal fallthrough (existing peer not found, caller tries insert).
type peerOutcome int

const (
	peerOutcomeNone peerOutcome = iota
	peerOutcomeAdded
	peerOutcomeUpdated
	peerOutcomeRejectedInvalid
	peerOutcomeRejectedFull
	peerOutcomeRejectedKey
)

// peerUpdate is the result of upserting a peer. changed is non-nil
// only for Added, or Updated with an observable change to publish.
type peerUpdate struct {
	key     netip.AddrPort
	outcome peerOutcome
	changed *PeerInfo
}

func (s *Server) learnPeer(addr *net.UDPAddr, name string, mode NodeMode, peerCount int, pubKey []byte) peerOutcome {
	update := s.upsertPeer(addr, name, mode, peerCount, pubKey)
	s.logPeerChange(update, name, mode, peerCount, addr)
	s.publishPeerChange(update)
	return update.outcome
}

func validatePeerUpdate(addr *net.UDPAddr, name string, mode NodeMode) bool {
	if name == "" && mode == ModeUnknown {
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

func (s *Server) upsertPeer(addr *net.UDPAddr, name string, mode NodeMode, peerCount int, pubKey []byte) peerUpdate {
	peerCount = clampPeerCount(peerCount)
	if !validatePeerUpdate(addr, name, mode) {
		return peerUpdate{outcome: peerOutcomeRejectedInvalid}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	update := s.updateExistingPeerLocked(addr, name, mode, peerCount, now, pubKey)
	if update.outcome != peerOutcomeNone {
		return update
	}
	return s.addNewPeerLocked(addr, name, mode, peerCount, now, pubKey)
}

// updateExistingPeerLocked updates a peer that already exists in the map.
// Caller must hold s.mu.
func (s *Server) updateExistingPeerLocked(addr *net.UDPAddr, name string, mode NodeMode, peerCount int, now time.Time, pubKey []byte) peerUpdate {
	key, peer := s.peerByAddrLocked(addr)
	if peer == nil {
		return peerUpdate{}
	}
	return s.updatePeerFieldsLocked(key, peer, name, mode, peerCount, now, pubKey)
}

// applyPeerFieldUpdates updates the mutable fields of a peer.
// Caller must hold s.mu.
func applyPeerFieldUpdates(peer *peer, name string, mode NodeMode, peerCount int, now time.Time, jitter time.Duration) {
	if name != "" {
		peer.name = name
	}
	if mode != ModeUnknown {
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
func computePeerInfoChange(peerAddr string, oldName string, oldMode NodeMode, oldCount int, wasConnected bool, peer *peer) *PeerInfo {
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
	if peer.pubKey != nil {
		if len(pubKey) == ed25519.PublicKeySize && !bytes.Equal(peer.pubKey, pubKey) {
			log.Warn("HELLO rejected: peer public key changed", "remote", peerAddr)
			return false, true
		}
		return false, false
	}
	if len(pubKey) == ed25519.PublicKeySize {
		peer.pubKey = append(ed25519.PublicKey(nil), pubKey...)
		return true, false
	}
	return false, false
}

// buildPeerUpdateAfterFields builds the peerUpdate once fields are
// applied. Caller must hold s.mu.
func (s *Server) buildPeerUpdateAfterFields(peerAddr netip.AddrPort, peer *peer, oldName string, oldMode NodeMode, oldCount int, wasConnected, pubLearned bool) peerUpdate {
	update := peerUpdate{
		key:     peerAddr,
		outcome: peerOutcomeUpdated,
		changed: computePeerInfoChange(peerAddr.String(), oldName, oldMode, oldCount, wasConnected, peer),
	}
	if pubLearned {
		s.indexPeerLocked(peerAddr, peer)
		info := peerInfo(peerAddr.String(), peer, false)
		update.changed = &info
	}
	return update
}

// updatePeerFieldsLocked updates an existing peer. Caller must hold s.mu.
// A differing pubKey rejects the whole update (TOFU), untouched.
func (s *Server) updatePeerFieldsLocked(peerAddr netip.AddrPort, peer *peer, name string, mode NodeMode, peerCount int, now time.Time, pubKey []byte) peerUpdate {
	pubLearned, rejected := learnPeerPubKeyLocked(peerAddr.String(), peer, pubKey)
	if rejected {
		return peerUpdate{key: peerAddr, outcome: peerOutcomeRejectedKey}
	}
	oldName, oldMode, oldCount := peer.name, peer.mode, peer.peerCount
	wasConnected := peer.connected
	applyPeerFieldUpdates(peer, name, mode, peerCount, now, s.newPingJitter())
	return s.buildPeerUpdateAfterFields(peerAddr, peer, oldName, oldMode, oldCount, wasConnected, pubLearned)
}

// createPeerLocked allocates and initializes a new peer struct.
// Caller must hold s.mu.
func createPeerLocked(addr *net.UDPAddr, name string, mode NodeMode, peerCount int, now time.Time, jitter time.Duration, pubKey []byte) *peer {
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

func attachPeerPubKey(created *peer, pubKey []byte) {
	if len(pubKey) == ed25519.PublicKeySize {
		created.pubKey = append(ed25519.PublicKey(nil), pubKey...)
	}
}

// indexPeerLocked maps a learned key fingerprint to its endpoint. The
// last learned endpoint wins; the old peer entry itself is untouched.
// Caller must hold s.mu.
func (s *Server) indexPeerLocked(key netip.AddrPort, knownPeer *peer) {
	if knownPeer.pubKey == nil {
		return
	}
	if s.directory == nil {
		s.directory = make(map[identity.Fingerprint]netip.AddrPort)
	}
	fingerprint := identity.FingerprintOf(knownPeer.pubKey)
	s.directory[fingerprint] = key
	s.forgetSearchLocked(fingerprint)
}

// unindexPeerLocked removes the mapping only when it still points at key.
// Caller must hold s.mu.
func (s *Server) unindexPeerLocked(key netip.AddrPort, knownPeer *peer) {
	if knownPeer.pubKey == nil || s.directory == nil {
		return
	}
	fingerprint := identity.FingerprintOf(knownPeer.pubKey)
	if s.directory[fingerprint] == key {
		delete(s.directory, fingerprint)
	}
}

// registerNewPeerLocked inserts a new peer and increments the counter.
// Caller must hold s.mu.
func (s *Server) registerNewPeerLocked(key netip.AddrPort, peer *peer) peerUpdate {
	s.peers[key] = peer
	s.indexPeerLocked(key, peer)
	info := peerInfo(key.String(), peer, false)
	return peerUpdate{
		key:     key,
		outcome: peerOutcomeAdded,
		changed: &info,
	}
}

// addNewPeerLocked adds a new peer to the map.
// Caller must hold s.mu.
func (s *Server) addNewPeerLocked(addr *net.UDPAddr, name string, mode NodeMode, peerCount int, now time.Time, pubKey []byte) peerUpdate {
	if name == "" {
		return peerUpdate{outcome: peerOutcomeRejectedInvalid}
	}
	if len(s.peers) >= maxPeers {
		return peerUpdate{outcome: peerOutcomeRejectedFull}
	}
	key := endpointKey(addr)
	jitter := s.newPingJitter()
	peer := createPeerLocked(addr, name, mode, peerCount, now, jitter, pubKey)
	return s.registerNewPeerLocked(key, peer)
}

func (s *Server) logPeerChange(update peerUpdate, name string, mode NodeMode, peerCount int, addr *net.UDPAddr) {
	switch update.outcome {
	case peerOutcomeAdded:
		log.Info("peer discovered by HELLO", "remote", update.key, "name", name,
			"mode", mode.String(), "peers", peerCount)
	case peerOutcomeUpdated:
		log.Debug("peer identified", "remote", update.key, "name", name,
			"mode", mode.String(), "peers", peerCount)
	default:
		log.Warn("HELLO ignored", "remote", addr.String(), "name", name, "mode", mode.String(),
			"peers", peerCount)
	}
}

func (s *Server) publishPeerChange(update peerUpdate) {
	if update.changed != nil {
		s.publish(EventPeer, *update.changed)
	}
}

// removePeerLocked removes a peer, returning its key and connected state.
// Caller must hold s.mu.
func (s *Server) removePeerLocked(remote *net.UDPAddr) (netip.AddrPort, bool) {
	key, peer := s.peerByAddrLocked(remote)
	if peer == nil {
		return netip.AddrPort{}, false
	}
	delete(s.peers, key)
	s.unindexPeerLocked(key, peer)
	return key, peer.connected
}

// dropPeer removes a peer and publishes the remaining list when it was
// connected. Pending peers are invisible and only stop being retried.
func (s *Server) dropPeer(remote *net.UDPAddr, reason string) {
	s.mu.Lock()
	key, connected := s.removePeerLocked(remote)
	s.mu.Unlock()
	if key == (netip.AddrPort{}) {
		return
	}
	log.Info("peer dropped", "remote", key, "reason", reason)
	if connected {
		if s.hooks.OnPeerLost != nil {
			s.hooks.OnPeerLost(remote)
		}
		s.publish(EventPeers, s.PeerInfos())
	}
}

// touchPeer refreshes liveness; allowPending lets pre-handshake peers talk.
// Reports whether the peer exists and was accepted.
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

func snapshotPeer(knownPeer *peer) PeerSnapshot {
	return PeerSnapshot{
		Addr:   knownPeer.addr,
		Name:   knownPeer.name,
		Mode:   knownPeer.mode,
		PubKey: append(ed25519.PublicKey(nil), knownPeer.pubKey...),
	}
}

// PeerSnapshotByKey returns a copy of the peer stored under key
// (an ip:port string in any representation).
func (s *Server) PeerSnapshotByKey(key string) (PeerSnapshot, bool) {
	endpoint, ok := endpointKeyFromString(key)
	if !ok {
		return PeerSnapshot{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	knownPeer, found := s.peers[endpoint]
	if !found {
		return PeerSnapshot{}, false
	}
	return snapshotPeer(knownPeer), true
}

// PeerSnapshotByAddr returns a copy of the peer at remote, if known.
func (s *Server) PeerSnapshotByAddr(remote *net.UDPAddr) (PeerSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, knownPeer := s.peerByAddrLocked(remote)
	if knownPeer == nil {
		return PeerSnapshot{}, false
	}
	return snapshotPeer(knownPeer), true
}

// ResolveKnownPeer finds a peer by key, resolving server to an address
// and retrying once by the resolved key when the direct lookup misses.
func (s *Server) ResolveKnownPeer(key, server string) (PeerSnapshot, string, error) {
	if snapshot, found := s.PeerSnapshotByKey(key); found {
		return snapshot, key, nil
	}
	resolved, err := resolvePeerTarget(server)
	if err != nil {
		return PeerSnapshot{}, "", err
	}
	resolvedKey := resolved.String()
	snapshot, found := s.PeerSnapshotByKey(resolvedKey)
	if !found {
		return PeerSnapshot{}, "", fmt.Errorf("%w: %s", ErrPeerNotFound, server)
	}
	return snapshot, resolvedKey, nil
}

// RemoteByFingerprint returns the address currently mapped to the given
// key fingerprint: the last endpoint learned for it, if any.
func (s *Server) RemoteByFingerprint(contactID string) (*net.UDPAddr, bool) {
	fingerprint, err := identity.ParseFingerprintHex(contactID)
	if err != nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, mapped := s.directory[fingerprint]
	if !mapped {
		return nil, false
	}
	knownPeer, present := s.peers[key]
	if !present {
		return nil, false
	}
	return knownPeer.addr, true
}

// PubKeyByAddr returns the public key learned from remote, if any.
func (s *Server) PubKeyByAddr(remote *net.UDPAddr) (ed25519.PublicKey, bool) {
	return s.learnedPubKey(remote)
}

// PeerLabel returns the known name for address, or address when unknown.
func (s *Server) PeerLabel(address string) string {
	return s.peerLabel(address)
}

// Name returns the advertised node name.
func (s *Server) Name() string {
	return s.name
}

// OwnPublicKey returns this node's public key, or nil without identity.
func (s *Server) OwnPublicKey() []byte {
	if s.identity == nil {
		return nil
	}
	return s.identity.PublicKey()
}

// OwnFingerprint returns this node's hex fingerprint, or "" without identity.
func (s *Server) OwnFingerprint() string {
	publicKey := s.OwnPublicKey()
	if publicKey == nil {
		return ""
	}
	return FingerprintHex(ed25519.PublicKey(publicKey))
}

// FingerprintHex returns the hex fingerprint of a public key.
func FingerprintHex(publicKey ed25519.PublicKey) string {
	fingerprint := identity.FingerprintOf(publicKey)
	return hex.EncodeToString(fingerprint[:])
}

// peerLabel returns the known name for address, or address when unknown.
// It is used for stored message authors, not for log labels.
func (s *Server) peerLabel(address string) string {
	endpoint, ok := endpointKeyFromString(address)
	if !ok {
		return address
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if peer, found := s.peers[endpoint]; found && peer.name != "" {
		return peer.name
	}
	return address
}

// collectConnectedPeerAddrsLocked returns sorted addresses of connected peers.
// Caller must hold s.mu.RLock.
func (s *Server) collectConnectedPeerAddrsLocked() []netip.AddrPort {
	addrs := make([]netip.AddrPort, 0, len(s.peers))
	for addr, peer := range s.peers {
		if peer.connected {
			addrs = append(addrs, addr)
		}
	}
	sort.Slice(addrs, func(i, j int) bool {
		if addrs[i].Port() != addrs[j].Port() {
			return addrs[j].Port() > addrs[i].Port()
		}
		return addrs[j].String() > addrs[i].String()
	})
	return addrs
}

// buildPeerInfosLocked builds PeerInfo slice from sorted addresses.
// Caller must hold s.mu.RLock.
func (s *Server) buildPeerInfosLocked(addrs []netip.AddrPort) []PeerInfo {
	out := make([]PeerInfo, 0, len(addrs))
	for _, addr := range addrs {
		peer := s.peers[addr]
		out = append(out, peerInfo(addr.String(), peer, true))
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
