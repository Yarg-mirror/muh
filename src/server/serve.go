package server

import (
	"errors"
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

func (s *Server) isServing() bool {
	s.serveMu.Lock()
	defer s.serveMu.Unlock()
	return s.serving
}

func (s *Server) Serve() {
	s.serveMu.Lock()
	if s.closed || s.serving {
		s.serveMu.Unlock()
		return
	}
	s.serving = true
	s.serveMu.Unlock()
	defer close(s.serveDone)

	log.Info("UDP server listen loop started", "port", s.Port)
	buffer := make([]byte, maxUDPPayload)
	for {
		bytesRead, remote, err := s.Conn.ReadFromUDP(buffer)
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
		s.handleDatagram(remote, buffer[:bytesRead])
	}
}

// handleDatagram decodes, validates and routes one received datagram.
func (s *Server) handleDatagram(remote *net.UDPAddr, data []byte) {
	remoteStr := remote.String()
	env, err := decodeEnvelope(data)
	if err != nil {
		log.Debug("envelope decode failed", "remote", remote.String(), "error", err)
		return
	}

	if err := env.ValidateBinary(); err != nil {
		log.Debug("invalid binary envelope", "remote", remote.String(), "error", err)
		return
	}

	// Handle endpoint discovery before fingerprint/peer checks.
	if s.handleEndpointDatagram(remote, env) {
		return
	}

	if !s.admitPeer(remote, env) {
		return
	}

	env.Sender = s.peerLabel(remoteStr)
	env.Recipient = s.name

	log.Debug("envelope received", "remote", remoteStr, "type", env.Type.String(), "sender", env.Sender, "seq", env.Seq)
	s.dispatchEnvelope(remote, env, data)
}

// handleEndpointDatagram serves discovery types that bypass peer admission.
// It reports whether the datagram was consumed.
func (s *Server) handleEndpointDatagram(remote *net.UDPAddr, env *envelope.Envelope) bool {
	switch env.Type {
	case envelope.ENDPOINT_QUERY:
		s.handleEndpointQuery(remote, env)
		return true
	case envelope.ENDPOINT_REPLY:
		log.Debug("unsolicited endpoint reply", "remote", remote.String())
		return true
	}
	return false
}

// admitPeer verifies fingerprints and registers the sender when allowed.
func (s *Server) admitPeer(remote *net.UDPAddr, env *envelope.Envelope) bool {
	expected := envelope.Fingerprint(remote.String())
	if env.SenderID != expected {
		log.Debug("sender ID mismatch", "remote", remote.String(),
			"got", env.SenderID, "expected", expected)
		return false
	}

	localID := s.endpointID(remote)
	if env.RecipientID != ([16]byte{}) && env.RecipientID != localID {
		log.Debug("recipient ID mismatch", "remote", remote.String(),
			"got", env.RecipientID, "expected", localID)
		return false
	}

	allowPending := env.Type == envelope.HELLO ||
		env.Type == envelope.HELLO_ACK || env.Type == envelope.REJECT ||
		env.Type == envelope.GOODBYE
	known, accepted := s.touchPeer(remote, allowPending)
	if known && !accepted {
		return false
	}
	if !known && env.Type != envelope.HELLO {
		s.rejectUnknownPeer(remote, env)
		return false
	}
	return true
}

// rejectUnknownPeer answers a first-contact non-HELLO envelope: REJECT is
// silently ignored, anything else gets RejectUnknownPeer.
func (s *Server) rejectUnknownPeer(remote *net.UDPAddr, env *envelope.Envelope) {
	if env.Type == envelope.REJECT {
		log.Debug("REJECT from unknown peer ignored", "remote", remote.String())
		return
	}
	s.sendReject(remote, envelope.RejectUnknownPeer)
}

// dispatchEnvelope calls the handler for the envelope type.
func (s *Server) dispatchEnvelope(remote *net.UDPAddr, env *envelope.Envelope, data []byte) {
	switch env.Type {
	case envelope.HELLO:
		s.handleHello(remote, env)
	case envelope.HELLO_ACK:
		s.handleHelloAck(remote, env)
	case envelope.PING:
		s.handlePing(remote, env)
	case envelope.PONG:
		s.handlePong(remote, env)
	case envelope.MSG:
		s.handleMsg(remote, env, data)
	case envelope.MSG_ACK:
		s.handleMsgAck(env)
	case envelope.PEERS:
		s.handlePeerList(remote, env, false)
	case envelope.PEERS_ACK:
		s.handlePeerList(remote, env, true)
	case envelope.REJECT:
		s.handleRejectEnvelope(remote, env)
	case envelope.GOODBYE:
		s.handleGoodbye(remote, env)
	default:
		log.Warn("unknown envelope type", "remote", remote.String(), "type", env.Type.String())
	}
}

func (s *Server) handleRejectEnvelope(remote *net.UDPAddr, env *envelope.Envelope) {
	reason, err := envelope.DecodeReject(env.Payload)
	if err != nil {
		log.Warn("invalid REJECT payload", "remote", remote.String(), "error", err)
		return
	}
	s.handleReject(remote, reason)
}
