package server

import (
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/log"

	"github.com/Yarg-mirror/muh/src/envelope"
)

// sendGoodbyes notifies every connected peer of this node's shutdown,
// uncapped: unlike PEERS (50 addresses), every connected peer must be told.
func (s *Server) sendGoodbyes() {
	addrs := s.connectedPeerAddrs()
	if len(addrs) == 0 {
		return
	}
	payload := envelope.EncodeGoodbye(time.Now().UTC())
	sent := 0
	for _, addr := range addrs {
		if err := s.sendPayload(addr, envelope.GOODBYE, payload); err == nil {
			sent++
		}
	}
	log.Info("goodbye sent to connected peers", "sent", sent, "total", len(addrs))
}

// connectedPeerAddrs snapshots the addresses of connected peers
// (pending peers excluded: they are not recipients).
func (s *Server) connectedPeerAddrs() []*net.UDPAddr {
	s.mu.RLock()
	defer s.mu.RUnlock()
	addrs := make([]*net.UDPAddr, 0, len(s.peers))
	for _, peer := range s.peers {
		if peer.connected {
			addrs = append(addrs, peer.addr)
		}
	}
	return addrs
}

// handleGoodbye drops the sender: it announced its shutdown, so it must
// not linger until liveness timeout. Admission already checked the
// timestamp freshness window; it is logged here for diagnostics.
func (s *Server) handleGoodbye(remote *net.UDPAddr, env *envelope.Envelope) {
	ts, err := envelope.DecodeGoodbye(env.Payload)
	if err != nil {
		log.Warn("invalid GOODBYE payload", "remote", remote.String(), "error", err)
		return
	}
	log.Info("peer goodbye received", "remote", remote.String(), "goodbye_at", ts.Format(time.RFC3339Nano))
	s.dropPeer(remote, "goodbye")
}

// goodbyeIsFresh reports whether a GOODBYE payload timestamp lies
// within goodbyeFreshWindow of now, rejecting replays and future
// timestamps outside the window. Invalid payloads are not fresh.
func goodbyeIsFresh(remote *net.UDPAddr, env *envelope.Envelope) bool {
	goodbyeAt, err := envelope.DecodeGoodbye(env.Payload)
	if err != nil {
		log.Warn("invalid GOODBYE payload", "remote", remote.String(),
			"error", err)
		return false
	}
	now := time.Now().UTC()
	if goodbyeAt.Before(now.Add(-goodbyeFreshWindow)) ||
		goodbyeAt.After(now.Add(goodbyeFreshWindow)) {
		log.Warn("out-of-window GOODBYE ignored", "remote", remote.String(),
			"goodbye_at", goodbyeAt.Format(time.RFC3339Nano))
		return false
	}
	return true
}
