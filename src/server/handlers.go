package server

import (
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
)

// handlePING responds to a PING with a PONG containing the timestamp and peer count.
func (s *Server) handlePING(remote *net.UDPAddr, env *envelope.Envelope) {
	log.Debug("PING received", "remote", remote.String())
	payload, err := envelope.EncodePong(env.Timestamp, s.advertisedPeerCount(remote))
	if err != nil {
		log.Error("failed to encode PONG payload", "remote", remote.String(), "error", err)
		return
	}
	pong := envelope.New(envelope.PONG)
	pong.Payload = payload
	if err := s.send(remote, pong); err != nil {
		log.Error("failed to respond PONG", "remote", remote.String(), "error", err)
	}
}

// handlePONG processes a PONG response: updates RTT and peer count, publishes peer change,
// and sends our peer list if the peer has fewer peers.
func (s *Server) handlePONG(remote *net.UDPAddr, env *envelope.Envelope) {
	pingTime, peerCount, err := envelope.DecodePong(env.Payload)
	if err != nil {
		log.Warn("invalid PONG payload, ignored", "remote", remote.String(), "error", err)
		return
	}
	peerCount = clampPeerCount(peerCount)
	rtt := time.Since(pingTime)
	var changed PeerInfo
	s.mu.Lock()
	peer, ok := s.peers[remote.String()]
	if ok {
		peer.rtt = rtt
		peer.peerCount = peerCount
		changed = PeerInfo{
			Address:   remote.String(),
			Name:      peer.name,
			Mode:      peer.mode,
			PeerCount: peer.peerCount,
			Latency:   formatDuration(peer.rtt),
		}
	}
	s.mu.Unlock()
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

// handleMSG stores the message, sends MSG_ACK, and marks delivered.
func (s *Server) handleMSG(remote *net.UDPAddr, env *envelope.Envelope, buf []byte, bytesRead int) {
	if env.Payload != nil && env.Sender != "" {
		recipient := env.Recipient
		if recipient == "" {
			recipient = s.name
		}
		raw := append([]byte(nil), buf[:bytesRead]...)
		s.recordIfChat(env.Sender, recipient, string(env.Payload),
			env.Checksum, env.Timestamp.Format(time.RFC3339Nano), raw)
		ackData, err := envelope.EncodeAck(env.Checksum)
		if err != nil {
			log.Error("failed to encode MSG_ACK payload", "remote", remote.String(), "error", err)
			return
		}
		ackEnv := envelope.New(envelope.MSG_ACK)
		ackEnv.Recipient = env.Sender
		ackEnv.Payload = ackData
		if err := s.send(remote, ackEnv); err != nil {
			log.Error("failed to send MSG_ACK", "remote", remote.String(), "error", err)
		} else {
			log.Info("MSG_ACK sent", "remote", remote.String(), "checksum", env.Checksum)
			s.markDelivered(env.Checksum)
		}
	}
}

// handleMSGACK marks the message as delivered.
func (s *Server) handleMSGACK(env *envelope.Envelope) {
	checksum, err := envelope.DecodeAck(env.Payload)
	if err != nil {
		log.Warn("invalid MSG_ACK payload", "error", err)
		return
	}
	s.markDelivered(checksum)
}

// handleEndpointQuery answers an ENDPOINT_QUERY with an ENDPOINT_REPLY.
func (s *Server) handleEndpointQuery(remote *net.UDPAddr, env *envelope.Envelope) {
	nonce, err := envelope.DecodeEndpointQuery(env.Payload)
	if err != nil {
		log.Warn("invalid endpoint query", "remote", remote.String(), "error", err)
		return
	}
	payload, err := envelope.EncodeEndpointReply(nonce, remote.String())
	if err != nil {
		log.Warn("failed to encode endpoint reply", "remote", remote.String(), "error", err)
		return
	}
	reply := envelope.New(envelope.ENDPOINT_REPLY)
	reply.Payload = payload
	if err := s.send(remote, reply); err != nil {
		log.Error("failed to send endpoint reply", "remote", remote.String(), "error", err)
		return
	}
	log.Debug("endpoint reply sent", "remote", remote.String(), "endpoint", remote.String())
}
