package server

import (
	"errors"
	"net"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
)

func (s *Server) Serve() {
	log.Info("UDP server listen loop started", "port", s.Port)
	buf := make([]byte, maxUDPPayload)
	for {
		bytesRead, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Error("UDP read error", "error", err)
			}
			return
		}
		if bytesRead > MaxMessageSize {
			log.Debug("packet too large", "size", bytesRead, "max", MaxMessageSize, "remote", remote.String())
			continue
		}

		env, err := decodeEnvelope(buf[:bytesRead])
		if err != nil {
			log.Debug("decode failed", "remote", remote.String(), "error", err)
			continue
		}

		if err := env.ValidateBinary(); err != nil {
			log.Debug("invalid binary envelope", "remote", remote.String(), "error", err)
			continue
		}

		// Handle endpoint discovery before fingerprint/peer checks
		switch env.Type {
		case envelope.ENDPOINT_QUERY:
			s.handleEndpointQuery(remote, env)
			continue
		case envelope.ENDPOINT_REPLY:
			log.Debug("unsolicited endpoint reply", "remote", remote.String())
			continue
		}

		// Fingerprint verification
		if env.SenderID != envelope.Fingerprint(remote.String()) {
			log.Debug("sender ID mismatch", "remote", remote.String(),
				"got", env.SenderID, "expected", envelope.Fingerprint(remote.String()))
			continue
		}

		localID := s.endpointID(remote)
		if env.RecipientID != ([16]byte{}) && env.RecipientID != localID {
			log.Debug("recipient ID mismatch", "remote", remote.String(),
				"got", env.RecipientID, "expected", localID)
			continue
		}

		allowPending := env.Type == envelope.HELLO ||
			env.Type == envelope.HELLO_ACK || env.Type == envelope.REJECT
		known, accepted := s.touchPeer(remote, allowPending)
		if known && !accepted {
			continue
		}
		if !known && env.Type != envelope.HELLO {
			s.sendReject(remote, envelope.RejectUnknownPeer)
			continue
		}

		env.Sender = s.peerLabel(remote.String())
		env.Recipient = s.name

		log.Debug("message received", "remote", remote.String(), "type", env.Type.String(), "seq", env.Seq)

		switch env.Type {
		case envelope.HELLO:
			s.handleHello(remote, env)
		case envelope.HELLO_ACK:
			s.handleHelloAck(remote, env)
		case envelope.PING:
			s.handlePING(remote, env)
		case envelope.PONG:
			s.handlePONG(remote, env)
		case envelope.MSG:
			s.handleMSG(remote, env, buf, bytesRead)
		case envelope.MSG_ACK:
			s.handleMSGACK(env)
		case envelope.PEERS:
			s.handlePeerList(remote, env, false)
		case envelope.PEERS_ACK:
			s.handlePeerList(remote, env, true)
		case envelope.REJECT:
			reason, err := envelope.DecodeReject(env.Payload)
			if err != nil {
				log.Warn("invalid REJECT payload", "remote", remote.String(), "error", err)
				break
			}
			reasonName := envelope.RejectReasonName(reason)
			log.Debug("REJECT received", "remote", remote.String(), "reason", reasonName)
			s.handleReject(remote, reasonName)
		default:
			log.Warn("unknown envelope type", "type", env.Type.String(), "remote", remote.String())
		}
	}
}
