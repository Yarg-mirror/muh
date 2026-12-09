package server

import (
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
)

// handlePing responds to a PING with a PONG containing the timestamp and peer count.
func (s *Server) handlePing(remote *net.UDPAddr, env *envelope.Envelope) {
	log.Debug("PING received", "remote", remote.String())
	payload, err := envelope.EncodePong(env.Timestamp, s.advertisedPeerCount(remote))
	if err != nil {
		log.Error("failed to encode PONG payload", "remote", remote.String(), "error", err)
		return
	}
	if err := s.sendPayload(remote, envelope.PONG, payload); err != nil {
		log.Error("failed to respond PONG", "remote", remote.String(), "error", err)
	}
}

// handlePong processes a PONG response: updates RTT and peer count, publishes peer change,
// and sends our peer list if the peer has fewer peers.
func (s *Server) handlePong(remote *net.UDPAddr, env *envelope.Envelope) {
	pingTime, peerCount, err := envelope.DecodePong(env.Payload)
	if err != nil {
		log.Warn("invalid PONG payload, ignored", "remote", remote.String(), "error", err)
		return
	}
	peerCount = clampPeerCount(peerCount)
	rtt := time.Since(pingTime)
	changed, ok := s.recordRtt(remote, rtt, peerCount)
	if changed.Address != "" {
		s.publish(EventPeer, changed)
	}
	log.Debug("RTT measured", "remote", remote.String(),
		"rtt", formatDuration(rtt), "peers", peerCount)
	// Share our list only with peers that have strictly fewer peers than us.
	if ok && peerCount < maxPeers && peerCount < s.advertisedPeerCount(remote) {
		if err := s.sendPeers(remote, false); err != nil {
			log.Error("failed to send PEERS", "remote", remote.String(), "error", err)
		}
	}
}

// recordRtt stores RTT and peer count for a known peer under lock and
// returns its updated PeerInfo (zero when the peer is unknown).
func (s *Server) recordRtt(remote *net.UDPAddr, rtt time.Duration, peerCount int) (PeerInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	peer, ok := s.peers[remote.String()]
	if !ok {
		return PeerInfo{}, false
	}
	peer.rtt = rtt
	peer.peerCount = peerCount
	return peerInfo(remote.String(), peer, true), true
}
