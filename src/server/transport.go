package server

import (
	"fmt"

	"github.com/kane/uchat/src/log"
	"net"

	"github.com/kane/uchat/src/envelope"
)

func (s *Server) encodeEnvelope(remote *net.UDPAddr, env *envelope.Envelope) ([]byte, error) {
	env.SenderID = s.endpointID(remote)
	env.RecipientID = envelope.Fingerprint(remote.String())
	return env.MarshalBinary()
}

// decodeEnvelope parses the binary UDP envelope format.
func decodeEnvelope(data []byte) (*envelope.Envelope, error) {
	env := &envelope.Envelope{}
	if err := env.UnmarshalBinary(data); err != nil {
		return nil, err
	}
	return env, nil
}

// sendPayload builds an envelope of the given type and sends it.
func (s *Server) sendPayload(remote *net.UDPAddr, typ envelope.EnvelopeType, payload []byte) error {
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
}

// send fills the envelope sender and recipient, then writes the binary envelope.
func (s *Server) send(remote *net.UDPAddr, env *envelope.Envelope) error {
	env.Sender = s.name
	if env.Recipient == "" {
		env.Recipient = s.peerLabel(remote.String())
	}
	data, err := s.encodeEnvelope(remote, env)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	return s.respond(remote, data)
}

func (s *Server) respond(remote *net.UDPAddr, data []byte) error {
	if _, err := s.Conn.WriteToUDP(data, remote); err != nil {
		log.Error("failed to respond to remote", "remote", remote.String(), "error", err)
		return err
	}
	log.Debug("response sent", "remote", remote.String(), "bytes", len(data))
	return nil
}
