package server

import (
	"fmt"
	"net"

	"github.com/kane/uchat/src/envelope"
)

// sendHello sends a HELLO or HELLO_ACK envelope to a remote peer.
func (s *Server) sendHello(remote *net.UDPAddr, typ envelope.EnvelopeType) error {
	payload, err := envelope.EncodeHello(s.mode, s.name, s.advertisedPeerCount(remote))
	if err != nil {
		return fmt.Errorf("encode HELLO payload: %w", err)
	}
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
}
