package mesh

import (
	"cmp"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

// sendPeers sends a PEERS or PEERS_ACK envelope to a remote peer.
func (s *Server) sendPeers(remote *net.UDPAddr, ack bool) error {
	payload, err := envelope.EncodePeerList(
		s.advertisedPeerCount(remote), s.sharedPeers(remote, ack))
	if err != nil {
		return fmt.Errorf("encode peer list: %w", err)
	}
	typ := envelope.PEERS
	if ack {
		typ = envelope.PEERS_ACK
	}
	if err := s.sendPayload(remote, typ, payload); err != nil {
		return err
	}
	return s.sendPeerLanList(remote)
}

// sendPeerLanList shares LAN candidates for connected peers whose
// public address matches the recipient's observed public address
// (or who are already reachable over the LAN).
func (s *Server) sendPeerLanList(remote *net.UDPAddr) error {
	entries := s.sharedLanEntries(remote)
	if len(entries) == 0 {
		return nil
	}
	payload, err := envelope.EncodePeerListLan(
		s.advertisedPeerCount(remote), entries)
	if err != nil {
		return fmt.Errorf("encode peer LAN list: %w", err)
	}
	return s.sendPayload(remote, envelope.PEERS_LAN, payload)
}

// sharedPeers returns connected peers, excluding remote, sorted by advertised
// peer count (descending for PEERS, ascending for PEERS_ACK).
func (s *Server) sharedPeers(remote *net.UDPAddr, ascending bool) []*net.UDPAddr {
	s.mu.RLock()
	list := make([]sharedPeerEntry, 0, len(s.peers))
	for _, peer := range s.peers {
		if peer.connected && !sameEndpoint(peer.addr, remote) {
			list = append(list, sharedPeerEntry{addr: peer.addr, count: peer.peerCount})
		}
	}
	s.mu.RUnlock()
	return sortSharedPeers(list, ascending)
}

type sharedPeerEntry struct {
	addr  *net.UDPAddr
	count int
}

func sortSharedPeers(list []sharedPeerEntry, ascending bool) []*net.UDPAddr {
	slices.SortFunc(list, func(a, b sharedPeerEntry) int {
		firstCount, secondCount := a.count, b.count
		if !ascending {
			firstCount, secondCount = b.count, a.count
		}
		if a.count != b.count {
			return cmp.Compare(firstCount, secondCount)
		}
		return strings.Compare(a.addr.String(), b.addr.String())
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
	added := s.learnGossipAddrs(remote, addrs)
	log.Debug("peer list received", "remote", remote.String(),
		"type", env.Type.String(), "peers", total, "listed", len(addrs),
		"added", added)
	if ack || total >= maxPeers {
		return
	}
	s.sendPeers(remote, true)
}

// tryLearnGossipAddr HELLOs one gossip address unless duplicate, self,
// known, or full. Reports sent and stop-when-full.
func (s *Server) tryLearnGossipAddr(remote *net.UDPAddr, addr, self *net.UDPAddr, seen map[string]struct{}) (added, full bool) {
	key := addr.String()
	if _, ok := seen[key]; ok {
		return false, false
	}
	seen[key] = struct{}{}
	if sameEndpoint(addr, self) || s.hasPeer(addr) {
		return false, false
	}
	if s.peerSlotsFull() {
		return false, true
	}
	if err := s.connect(key, true); err != nil {
		log.Debug("gossip connect failed", "remote", remote.String(),
			"target", key, "error", err)
		return false, false
	}
	return true, false
}

// learnGossipAddrs HELLOs unknown listed addresses, skipping duplicates,
// self, known peers, and stopping when peer slots are full.
func (s *Server) learnGossipAddrs(remote *net.UDPAddr, addrs []*net.UDPAddr) int {
	self := s.localAddressFor(remote)
	seen := make(map[string]struct{}, len(addrs))
	added := 0
	for _, addr := range addrs {
		learned, full := s.tryLearnGossipAddr(remote, addr, self, seen)
		if learned {
			added++
		}
		if full {
			break
		}
	}
	return added
}
