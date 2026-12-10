package server

import (
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/log"

	"github.com/Yarg-mirror/muh/src/envelope"
)

// sendGoodbyes notifies every connected peer that this node is
// shutting down, so peers drop it immediately instead of waiting for
// the liveness timeout. The fan-out is uncapped: unlike PEERS
// exchanges (50 addresses), every connected peer must be told.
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

// handleGoodbye drops the sender: it announced its own shutdown, so
// it must not linger until the liveness timeout. The timestamp is
// informational only (sender clock, possibly skewed) and never used
// for ordering.
func (s *Server) handleGoodbye(remote *net.UDPAddr, env *envelope.Envelope) {
	ts, err := envelope.DecodeGoodbye(env.Payload)
	if err != nil {
		log.Warn("invalid GOODBYE payload", "remote", remote.String(), "error", err)
		return
	}
	log.Info("peer goodbye received", "remote", remote.String(), "goodbye_at", ts.Format(time.RFC3339Nano))
	s.dropPeer(remote, "goodbye")
}
