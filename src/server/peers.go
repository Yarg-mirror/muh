package server

import (
	"github.com/kane/uchat/src/log"
	"net"
	"sort"
	"time"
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

// setPeerCount stores the peer count advertised by remote and publishes the
// change when it differs.
func (s *Server) setPeerCount(remote *net.UDPAddr, count int) {
	count = clampPeerCount(count)
	var changed PeerInfo
	s.mu.Lock()
	if peer, ok := s.peers[remote.String()]; ok && peer.peerCount != count {
		peer.peerCount = count
		changed = PeerInfo{
			Address:   remote.String(),
			Name:      peer.name,
			Mode:      peer.mode,
			PeerCount: count,
			Latency:   formatDuration(peer.rtt),
		}
	}
	s.mu.Unlock()
	if changed.Address != "" {
		s.publish(EventPeer, changed)
	}
}

// hasPeer reports whether addr is already known, pending or connected.
func (s *Server) hasPeer(addr *net.UDPAddr) bool {
	key := addr.String()
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.peers[key]; ok {
		return true
	}
	for _, peer := range s.peers {
		if peer.addr.IP.Equal(addr.IP) && peer.addr.Port == addr.Port {
			return true
		}
	}
	return false
}

func (s *Server) peerSlotsFull() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.peers) >= maxPeers
}

// peerUpdate is the result of upserting a peer.
type peerUpdate struct {
	key     string
	found   bool
	added   bool
	changed PeerInfo
}

func (s *Server) learnPeer(addr *net.UDPAddr, name, mode string, peerCount int) bool {
	update := s.upsertPeer(addr, name, mode, peerCount)
	s.logPeerChange(update, name, mode, peerCount, addr)
	s.publishPeerChange(update)
	return update.found
}

// upsertPeer updates an existing peer or adds a new one.
func (s *Server) upsertPeer(addr *net.UDPAddr, name, mode string, peerCount int) peerUpdate {
	peerCount = clampPeerCount(peerCount)
	if name == "" && mode == "" {
		return peerUpdate{}
	}
	if name != "" {
		if err := ValidateName(name); err != nil {
			log.Warn("invalid peer name", "remote", addr.String(), "error", err)
			return peerUpdate{}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if update := s.updateExistingPeerLocked(addr, name, mode, peerCount, now); update.found {
		return update
	}
	return s.addNewPeerLocked(addr, name, mode, peerCount, now)
}

// updateExistingPeerLocked updates a peer that already exists in the map.
// Caller must hold s.mu.
func (s *Server) updateExistingPeerLocked(addr *net.UDPAddr, name, mode string, peerCount int, now time.Time) peerUpdate {
	for peerAddr, peer := range s.peers {
		if peer.addr.IP.Equal(addr.IP) && peer.addr.Port == addr.Port {
			return s.updatePeerFieldsLocked(peerAddr, peer, name, mode, peerCount, now)
		}
	}
	return peerUpdate{}
}

// updatePeerFieldsLocked updates the fields of an existing peer.
// Caller must hold s.mu.
func (s *Server) updatePeerFieldsLocked(peerAddr string, peer *peer, name, mode string, peerCount int, now time.Time) peerUpdate {
	oldName, oldMode, oldCount := peer.name, peer.mode, peer.peerCount
	wasConnected := peer.connected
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
	peer.pingJitter = s.newPingJitter()

	update := peerUpdate{
		key:   peerAddr,
		found: true,
	}
	if oldName != peer.name || oldMode != peer.mode || oldCount != peer.peerCount || !wasConnected {
		update.changed = PeerInfo{
			Address:   update.key,
			Name:      peer.name,
			Mode:      peer.mode,
			PeerCount: peer.peerCount,
		}
	}
	if !wasConnected {
		s.connectedCount++
	}
	return update
}

// addNewPeerLocked adds a new peer to the map.
// Caller must hold s.mu.
func (s *Server) addNewPeerLocked(addr *net.UDPAddr, name, mode string, peerCount int, now time.Time) peerUpdate {
	if name == "" || len(s.peers) >= maxPeers {
		return peerUpdate{}
	}
	copied := &net.UDPAddr{
		IP:   append(net.IP(nil), addr.IP...),
		Port: addr.Port,
		Zone: addr.Zone,
	}
	key := addr.String()
	s.peers[key] = &peer{
		addr:         copied,
		name:         name,
		mode:         mode,
		peerCount:    peerCount,
		connected:    true,
		lastActivity: now,
		pingJitter:   s.newPingJitter(),
	}
	s.connectedCount++
	return peerUpdate{
		key:   key,
		found: true,
		added: true,
		changed: PeerInfo{
			Address:   key,
			Name:      name,
			Mode:      mode,
			PeerCount: peerCount,
		},
	}
}

// logPeerChange logs peer addition or identification.
func (s *Server) logPeerChange(update peerUpdate, name, mode string, peerCount int, addr *net.UDPAddr) {
	switch {
	case update.added:
		log.Info("peer discovered by HELLO", "peer", update.key, "name", name,
			"mode", mode, "peers", peerCount)
	case update.found:
		log.Debug("peer identified", "peer", update.key, "name", name,
			"mode", mode, "peers", peerCount)
	default:
		log.Warn("HELLO from unknown peer ignored: peer limit reached",
			"remote", addr.String(), "name", name, "mode", mode,
			"peers", peerCount)
	}
}

// publishPeerChange publishes peer event if needed.
func (s *Server) publishPeerChange(update peerUpdate) {
	if update.found && (update.added || update.changed.Address != "") {
		s.publish(EventPeer, update.changed)
	}
}

// dropPeer removes a peer and publishes the remaining list when it was
// connected. Pending peers are invisible and only stop being retried.
func (s *Server) dropPeer(remote *net.UDPAddr, reason string) {
	s.mu.Lock()
	key := ""
	connected := false
	for peerAddr, peer := range s.peers {
		if peer.addr.IP.Equal(remote.IP) && peer.addr.Port == remote.Port {
			key, connected = peerAddr, peer.connected
			delete(s.peers, peerAddr)
			break
		}
	}
	if connected {
		s.connectedCount--
	}
	s.mu.Unlock()
	if key == "" {
		return
	}
	log.Info("peer dropped", "peer", key, "reason", reason)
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
	for _, peer := range s.peers {
		if peer.addr.IP.Equal(addr.IP) && peer.addr.Port == addr.Port {
			if !peer.connected && !allowPending {
				return true, false
			}
			peer.lastActivity = now
			peer.missed = 0
			peer.pingJitter = s.newPingJitter()
			return true, true
		}
	}
	return false, false
}

// peerLabel returns the known name for address, or address when unknown.
// It is used for stored message authors, not for log labels.
func (s *Server) peerLabel(address string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if peer, ok := s.peers[address]; ok && peer.name != "" {
		return peer.name
	}
	for _, peer := range s.peers {
		if peer.name != "" && peer.addr.String() == address {
			return peer.name
		}
	}
	return address
}

// PeerInfos returns peer addresses with the identity reported by HELLO.
func (s *Server) PeerInfos() []PeerInfo {
	s.mu.RLock()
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

	out := make([]PeerInfo, 0, len(addrs))
	for _, addr := range addrs {
		peer := s.peers[addr]
		out = append(out, PeerInfo{
			Address:   addr,
			Name:      peer.name,
			Mode:      peer.mode,
			PeerCount: peer.peerCount,
			Latency:   formatDuration(peer.rtt),
		})
	}
	log.Debug("peers listed", "count", len(out))
	s.mu.RUnlock()
	return out
}
