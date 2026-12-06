package server

import (
	"fmt"
	"net"
	"sort"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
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
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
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
	for _, peer := range s.peers {
		if !peer.connected {
			continue
		}
		if peer.addr.IP.Equal(remote.IP) && peer.addr.Port == remote.Port {
			continue
		}
		list = append(list, entry{addr: peer.addr, count: peer.peerCount})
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
