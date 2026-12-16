package mesh

import (
	"fmt"
	"net/netip"
	"sort"

	"github.com/Yarg-mirror/muh/src/identity"
)

func (s *Server) PeerInfos() []PeerInfo {
	s.mu.RLock()
	addrs := s.collectConnectedPeerAddrsLocked()
	out := s.buildPeerInfosLocked(addrs)
	s.mu.RUnlock()
	return out
}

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

func (s *Server) buildPeerInfosLocked(addrs []netip.AddrPort) []PeerInfo {
	out := make([]PeerInfo, 0, len(addrs))
	for _, addr := range addrs {
		peer := s.peers[addr]
		out = append(out, peerInfo(addr.String(), peer, true))
	}
	return out
}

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
	if peer.userPubKey != nil {
		info.UserID = fmt.Sprintf("%x", identity.FingerprintOf(peer.userPubKey))
	}
	if includeLatency {
		info.Latency = formatDuration(peer.rtt)
	}
	return info
}

func computePeerInfoChange(peerAddr string, oldName string, oldMode NodeMode, oldCount int, wasConnected bool, peer *peer) *PeerInfo {
	if oldName != peer.name || oldMode != peer.mode ||
		oldCount != peer.peerCount || !wasConnected {
		info := peerInfo(peerAddr, peer, false)
		return &info
	}
	return nil
}

func clampPeerCount(count int) int {
	if count < 0 {
		return 0
	}
	if count > maxPeers {
		return maxPeers
	}
	return count
}
