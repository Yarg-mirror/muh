package server

import (
	crand "crypto/rand"
	"fmt"
	"github.com/kane/uchat/src/log"
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
)

func (s *Server) sendHello(remote *net.UDPAddr, typ envelope.EnvelopeType) error {
	payload, err := envelope.EncodeHello(s.mode, s.name, s.advertisedPeerCount(remote))
	if err != nil {
		return fmt.Errorf("encode HELLO payload: %w", err)
	}
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
}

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

// DiscoverEndpoint asks a public uchat node for the source endpoint it
// observes and uses it as the advertised endpoint.
func (s *Server) DiscoverEndpoint(observer string) error {
	addr, err := net.ResolveUDPAddr("udp", observer)
	if err != nil || !validPeerTarget(addr) {
		return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, observer)
	}
	var nonce [envelope.EndpointNonceSize]byte
	if _, err := crand.Read(nonce[:]); err != nil {
		return fmt.Errorf("generate discovery nonce: %w", err)
	}
	env := envelope.New(envelope.ENDPOINT_QUERY)
	env.Payload = envelope.EncodeEndpointQuery(nonce)
	data, err := s.encodeEnvelope(addr, env)
	if err != nil {
		return fmt.Errorf("encode endpoint query: %w", err)
	}
	if _, err := s.Conn.WriteToUDP(data, addr); err != nil {
		return fmt.Errorf("send endpoint query: %w", err)
	}
	if err := s.Conn.SetReadDeadline(time.Now().Add(endpointDiscoveryTimeout)); err != nil {
		return fmt.Errorf("set discovery deadline: %w", err)
	}
	defer s.Conn.SetReadDeadline(time.Time{})

	buf := make([]byte, MaxMessageSize)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			return fmt.Errorf("read endpoint reply: %w", err)
		}
		reply := &envelope.Envelope{}
		if err := reply.UnmarshalBinary(buf[:n]); err != nil {
			continue
		}
		if err := reply.ValidateBinary(); err != nil {
			continue
		}
		if reply.Type != envelope.ENDPOINT_REPLY {
			continue
		}
		if !sameEndpoint(remote, addr) {
			continue
		}
		gotNonce, endpoint, err := envelope.DecodeEndpointReply(reply.Payload)
		if err != nil || gotNonce != nonce {
			continue
		}
		observed, err := net.ResolveUDPAddr("udp", endpoint)
		if err != nil || !validPeerTarget(observed) {
			continue
		}
		return s.SetAdvertise(observed.String())
	}
}

// handleEndpointQuery answers the observed source endpoint to any requester.
func (s *Server) handleEndpointQuery(remote *net.UDPAddr, env *envelope.Envelope) {
	nonce, err := envelope.DecodeEndpointQuery(env.Payload)
	if err != nil {
		log.Warn("invalid endpoint query", "remote", remote.String(),
			"error", err)
		return
	}
	payload, err := envelope.EncodeEndpointReply(nonce, remote.String())
	if err != nil {
		log.Warn("failed to encode endpoint reply", "remote", remote.String(),
			"error", err)
		return
	}
	reply := envelope.New(envelope.ENDPOINT_REPLY)
	reply.Payload = payload
	if err := s.send(remote, reply); err != nil {
		log.Error("failed to send endpoint reply", "remote", remote.String(),
			"error", err)
		return
	}
	log.Debug("endpoint reply sent", "remote", remote.String(),
		"endpoint", remote.String())
}

// SetAdvertise sets the public endpoint used in envelope fingerprints. It is
// for nodes behind a NAT, a 1:1 NAT or a container port mapping.
func (s *Server) SetAdvertise(endpoint string) error {
	addr, err := net.ResolveUDPAddr("udp", endpoint)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, endpoint)
	}
	if !validPeerTarget(addr) {
		return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, endpoint)
	}
	copied := &net.UDPAddr{
		IP:   append(net.IP(nil), addr.IP...),
		Port: addr.Port,
		Zone: addr.Zone,
	}
	s.advertised = copied
	return nil
}

// endpointID fingerprints the advertised endpoint when configured, otherwise
// the local endpoint as seen by remote.
func (s *Server) endpointID(remote *net.UDPAddr) [16]byte {
	if s.advertised != nil {
		return envelope.Fingerprint(s.advertised.String())
	}
	return envelope.Fingerprint(s.localAddressFor(remote).String())
}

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
	return s.Respond(remote, data)
}

func (s *Server) Respond(remote *net.UDPAddr, data []byte) error {
	if _, err := s.Conn.WriteToUDP(data, remote); err != nil {
		log.Error("failed to respond to remote", "remote", remote.String(), "error", err)
		return err
	}
	log.Debug("response sent", "remote", remote.String(), "bytes", len(data))
	return nil
}
