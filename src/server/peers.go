package server

import (
	"github.com/kane/uchat/src/log"
	"net"
	"sort"
	"time"

	"github.com/kane/uchat/src/envelope"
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
	if p, ok := s.peers[remote.String()]; ok && p.peerCount != count {
		p.peerCount = count
		changed = PeerInfo{
			Address:   remote.String(),
			Name:      p.name,
			Mode:      p.mode,
			PeerCount: count,
			Latency:   formatDuration(p.rtt),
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
	for _, p := range s.peers {
		if p.addr.IP.Equal(addr.IP) && p.addr.Port == addr.Port {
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

// sharedPeers returns connected peers, excluding remote, sorted by advertised
// peer count (descending for PEERS, ascending for PEERS_ACK).
func (s *Server) sharedPeers(remote *net.UDPAddr, ascending bool) []*net.UDPAddr {
	type entry struct {
		addr  *net.UDPAddr
		count int
	}
	s.mu.RLock()
	list := make([]entry, 0, len(s.peers))
	for _, p := range s.peers {
		if !p.connected {
			continue
		}
		if p.addr.IP.Equal(remote.IP) && p.addr.Port == remote.Port {
			continue
		}
		list = append(list, entry{addr: p.addr, count: p.peerCount})
	}
	s.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			if ascending {
				return list[i].count < list[j].count
			}
			return list[i].count > list[j].count
		}
		return list[i].addr.String() < list[j].addr.String()
	})
	if len(list) > envelope.MaxSharedPeers {
		list = list[:envelope.MaxSharedPeers]
	}
	addrs := make([]*net.UDPAddr, len(list))
	for i := range list {
		addrs[i] = list[i].addr
	}
	return addrs
}

// handlePeerList learns addresses from PEERS or PEERS_ACK, HELLOs the new
// ones, and answers PEERS with PEERS_ACK unless the sender is full.
func (s *Server) handlePeerList(remote *net.UDPAddr, env *envelope.Envelope, ack bool) {
	total, addrs, err := envelope.DecodePeerList(env.Payload)
	if err != nil {
		log.Warn("invalid peer list payload", "remote", remote.String(),
			"type", env.Type.String(), "error", err)
		return
	}
	s.setPeerCount(remote, total)

	self := s.localAddressFor(remote)
	seen := make(map[string]struct{}, len(addrs))
	added := 0
	for _, addr := range addrs {
		key := addr.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if addr.IP.Equal(self.IP) && addr.Port == self.Port {
			continue
		}
		if s.hasPeer(addr) {
			continue
		}
		if s.peerSlotsFull() {
			break
		}
		if err := s.connect(key, true); err != nil {
			log.Debug("gossip connect failed", "remote", remote.String(),
				"peer", key, "error", err)
			continue
		}
		added++
	}
	log.Debug("peer list received", "remote", remote.String(),
		"type", env.Type.String(), "peers", total, "listed", len(addrs),
		"added", added)
	if ack || total >= maxPeers {
		return
	}
	if err := s.sendPeers(remote, true); err != nil {
		log.Error("failed to send PEERS_ACK", "remote", remote.String(),
			"error", err)
	}
}

func (s *Server) learnPeer(addr *net.UDPAddr, name, mode string, peerCount int) bool {
	peerCount = clampPeerCount(peerCount)
	if name == "" && mode == "" {
		return false
	}
	if name != "" {
		if err := ValidateName(name); err != nil {
			log.Warn("invalid peer name", "remote", addr.String(), "error", err)
			return false
		}
	}

	s.mu.Lock()
	now := time.Now()
	var key string
	found := false
	added := false
	var changed PeerInfo
	for k, p := range s.peers {
		if p.addr.IP.Equal(addr.IP) && p.addr.Port == addr.Port {
			oldName, oldMode, oldCount := p.name, p.mode, p.peerCount
			wasConnected := p.connected
			if name != "" {
				p.name = name
			}
			if mode != "" {
				p.mode = mode
			}
			p.peerCount = peerCount
			p.connected = true
			p.helloRetries = 0
			p.lastActivity = now
			p.missed = 0
			p.pingJitter = s.newPingJitter()
			key, found = k, true
			if oldName != p.name || oldMode != p.mode ||
				oldCount != p.peerCount || !wasConnected {
				changed = PeerInfo{
					Address:   key,
					Name:      p.name,
					Mode:      p.mode,
					PeerCount: p.peerCount,
				}
			}
			break
		}
	}
	if !found && name != "" && len(s.peers) < maxPeers {
		copied := &net.UDPAddr{
			IP:   append(net.IP(nil), addr.IP...),
			Port: addr.Port,
			Zone: addr.Zone,
		}
		s.peers[addr.String()] = &peer{
			addr:         copied,
			name:         name,
			mode:         mode,
			peerCount:    peerCount,
			connected:    true,
			lastActivity: now,
			pingJitter:   s.newPingJitter(),
		}
		key, found, added = addr.String(), true, true
		changed = PeerInfo{
			Address:   key,
			Name:      name,
			Mode:      mode,
			PeerCount: peerCount,
		}
	}
	s.mu.Unlock()

	switch {
	case added:
		log.Info("peer discovered by HELLO", "peer", key, "name", name,
			"mode", mode, "peers", peerCount)
	case found:
		log.Debug("peer identified", "peer", key, "name", name,
			"mode", mode, "peers", peerCount)
	default:
		log.Warn("HELLO from unknown peer ignored: peer limit reached",
			"remote", addr.String(), "name", name, "mode", mode,
			"peers", peerCount)
	}
	if found && (added || changed.Address != "") {
		s.publish(EventPeer, changed)
	}
	return found
}

// dropPeer removes a peer and publishes the remaining list when it was
// connected. Pending peers are invisible and only stop being retried.
func (s *Server) dropPeer(remote *net.UDPAddr, reason string) {
	s.mu.Lock()
	key := ""
	connected := false
	for k, p := range s.peers {
		if p.addr.IP.Equal(remote.IP) && p.addr.Port == remote.Port {
			key, connected = k, p.connected
			delete(s.peers, k)
			break
		}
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
	for _, p := range s.peers {
		if p.addr.IP.Equal(addr.IP) && p.addr.Port == addr.Port {
			if !p.connected && !allowPending {
				return true, false
			}
			p.lastActivity = now
			p.missed = 0
			p.pingJitter = s.newPingJitter()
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
	if p, ok := s.peers[address]; ok && p.name != "" {
		return p.name
	}
	for _, p := range s.peers {
		if p.name != "" && p.addr.String() == address {
			return p.name
		}
	}
	return address
}

// PeerInfos returns peer addresses with the identity reported by HELLO.
func (s *Server) PeerInfos() []PeerInfo {
	type peerEntry struct {
		info PeerInfo
		port int
	}
	s.mu.RLock()
	entries := make([]peerEntry, 0, len(s.peers))
	for addr, p := range s.peers {
		if !p.connected {
			continue
		}
		entries = append(entries, peerEntry{
			info: PeerInfo{
				Address:   addr,
				Name:      p.name,
				Mode:      p.mode,
				PeerCount: p.peerCount,
				Latency:   formatDuration(p.rtt),
			},
			port: p.addr.Port,
		})
	}
	s.mu.RUnlock()

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].port != entries[j].port {
			return entries[i].port < entries[j].port
		}
		return entries[i].info.Address < entries[j].info.Address
	})
	out := make([]PeerInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.info)
	}
	log.Debug("peers listed", "count", len(out))
	return out
}

// isSelf reports whether addr is this node's own UDP endpoint.
func (s *Server) isSelf(addr *net.UDPAddr) bool {
	local, ok := s.Conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.Port != local.Port {
		return false
	}
	if local.IP != nil && !local.IP.IsUnspecified() {
		return local.IP.Equal(addr.IP)
	}
	if addr.IP.IsLoopback() {
		return true
	}
	src := s.localAddressFor(addr)
	return src != nil && src.IP.Equal(addr.IP) && src.Port == addr.Port
}

func sameEndpoint(a, b *net.UDPAddr) bool {
	return a != nil && b != nil && a.IP.Equal(b.IP) && a.Port == b.Port
}

// localAddressFor returns the local address used to reach remote. When the
// listener is bound to a wildcard address, it asks the routing table.
func (s *Server) localAddressFor(remote *net.UDPAddr) *net.UDPAddr {
	local, ok := s.Conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return remote
	}
	if local.IP != nil && !local.IP.IsUnspecified() {
		return local
	}
	conn, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		return local
	}
	defer conn.Close()
	src, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return local
	}
	return &net.UDPAddr{
		IP:   src.IP,
		Port: local.Port,
		Zone: local.Zone,
	}
}

// invalidPeerTarget returns the refusal reason for addr, or an empty string
// when addr can be used as a destination.
func invalidPeerTarget(addr *net.UDPAddr) string {
	if addr == nil {
		return "nil_address"
	}
	if addr.IP == nil {
		return "missing_ip"
	}
	if addr.Port == 0 {
		return "port_zero"
	}
	for _, rule := range invalidPeerIPRules {
		if rule.reject(addr.IP) {
			return rule.name
		}
	}
	return ""
}

// validPeerTarget reports whether addr can be used as a destination.
func validPeerTarget(addr *net.UDPAddr) bool {
	return invalidPeerTarget(addr) == ""
}
