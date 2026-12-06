package server

import (
	"errors"
	"github.com/kane/uchat/src/log"
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
)

func (s *Server) Serve() {
	log.Info("UDP server listen loop started", "port", s.Port)
	buf := make([]byte, maxUDPPayload)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			log.Error("UDP read error", "port", s.Port, "error", err)
			continue
		}
		if n > MaxMessageSize {
			log.Warn("datagram exceeds max size", "remote", remote.String(),
				"bytes", n, "max", MaxMessageSize)
			continue
		}

		env, err := decodeEnvelope(buf[:n])
		if err != nil {
			log.Warn("invalid binary envelope, dropping message",
				"remote", remote.String(), "error", err)
			continue
		}

		if err := env.ValidateBinary(); err != nil {
			log.Warn("invalid binary envelope checksum, dropping message",
				"remote", remote.String(), "error", err)
			continue
		}
		switch env.Type {
		case envelope.ENDPOINT_QUERY:
			s.handleEndpointQuery(remote, env)
			continue
		case envelope.ENDPOINT_REPLY:
			log.Debug("unsolicited endpoint reply", "remote", remote.String())
			continue
		}
		env.Sender = s.peerLabel(remote.String())
		env.Recipient = s.name
		if env.SenderID != envelope.Fingerprint(remote.String()) {
			log.Warn("sender fingerprint mismatch, dropping message",
				"remote", remote.String())
			continue
		}
		localID := s.endpointID(remote)
		if env.RecipientID != ([16]byte{}) && env.RecipientID != localID {
			log.Warn("recipient fingerprint mismatch, dropping message",
				"remote", remote.String())
			continue
		}

		allowPending := env.Type == envelope.HELLO ||
			env.Type == envelope.HELLO_ACK || env.Type == envelope.REJECT
		known, accepted := s.touchPeer(remote, allowPending)
		if known && !accepted {
			log.Debug("dropped envelope from pending peer",
				"remote", remote.String(), "type", env.Type.String())
			continue
		}
		if !known && env.Type != envelope.HELLO {
			if env.Type != envelope.REJECT {
				log.Warn("rejected envelope from unknown peer",
					"remote", remote.String(), "type", env.Type.String())
				s.sendReject(remote, envelope.RejectUnknownPeer)
			} else {
				log.Warn("dropped REJECT from unknown peer", "remote", remote.String())
			}
			continue
		}

		log.Debug("message received", "remote", remote.String(), "type", env.Type.String(), "seq", env.Seq)
		switch env.Type {
		case envelope.HELLO:
			s.handleHello(remote, env)
		case envelope.HELLO_ACK:
			s.handleHelloAck(remote, env)
		case envelope.PING:
			log.Debug("PING received", "remote", remote.String())
			payload, err := envelope.EncodePong(env.Timestamp,
				s.advertisedPeerCount(remote))
			if err != nil {
				log.Error("failed to encode PONG payload",
					"remote", remote.String(), "error", err)
				break
			}
			pong := envelope.New(envelope.PONG)
			pong.Payload = payload
			if err := s.send(remote, pong); err != nil {
				log.Error("failed to respond PONG", "remote", remote.String(), "error", err)
			}
		case envelope.PONG:
			t, peerCount, err := envelope.DecodePong(env.Payload)
			if err != nil {
				log.Warn("invalid PONG payload, ignored",
					"remote", remote.String(), "error", err)
				break
			}
			peerCount = clampPeerCount(peerCount)
			rtt := time.Since(t)
			var changed PeerInfo
			s.mu.Lock()
			p, ok := s.peers[remote.String()]
			if ok {
				p.rtt = rtt
				p.peerCount = peerCount
				changed = PeerInfo{
					Address:   remote.String(),
					Name:      p.name,
					Mode:      p.mode,
					PeerCount: p.peerCount,
					Latency:   formatDuration(p.rtt),
				}
			}
			s.mu.Unlock()
			if changed.Address != "" {
				s.publish(EventPeer, changed)
			}
			log.Debug("RTT measured", "remote", remote.String(),
				"rtt", formatDuration(rtt), "peers", peerCount)
			// Share our list only with peers that have strictly fewer
			// peers than us.
			if ok && peerCount < maxPeers &&
				peerCount < s.advertisedPeerCount(remote) {
				if err := s.sendPeers(remote, false); err != nil {
					log.Error("failed to send PEERS",
						"remote", remote.String(), "error", err)
				}
			}
		case envelope.MSG:
			if env.Payload != nil && env.Sender != "" {
				recipient := env.Recipient
				if recipient == "" {
					recipient = s.name
				}
				raw := append([]byte(nil), buf[:n]...)
				s.recordIfChat(env.Sender, recipient, string(env.Payload),
					env.Checksum, env.Timestamp.Format(time.RFC3339Nano), raw)
				ackData, err := envelope.EncodeAck(env.Checksum)
				if err != nil {
					log.Error("failed to encode MSG_ACK payload",
						"remote", remote.String(), "error", err)
					break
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
		case envelope.MSG_ACK:
			checksum, err := envelope.DecodeAck(env.Payload)
			if err != nil {
				log.Warn("invalid MSG_ACK payload",
					"remote", remote.String(), "error", err)
				break
			}
			s.markDelivered(checksum)
		case envelope.PEERS:
			s.handlePeerList(remote, env, false)
		case envelope.PEERS_ACK:
			s.handlePeerList(remote, env, true)
		case envelope.REJECT:
			reason, err := envelope.DecodeReject(env.Payload)
			if err != nil {
				log.Warn("invalid REJECT payload",
					"remote", remote.String(), "error", err)
				break
			}
			reasonName := envelope.RejectReasonName(reason)
			log.Debug("REJECT received", "remote", remote.String(),
				"reason", reasonName)
			s.handleReject(remote, reasonName)
		default:
			log.Warn("unknown envelope type", "type", env.Type.String(), "remote", remote.String())
		}
	}
}

