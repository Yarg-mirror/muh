package server

import (
	crand "crypto/rand"
	"fmt"
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
)

// DiscoverEndpoint asks a public uchat node for the source endpoint it
// observes and uses it as the advertised endpoint.
func (s *Server) DiscoverEndpoint(observer string) error {
	if s.isServing() {
		return fmt.Errorf("endpoint discovery requires Serve to be stopped")
	}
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
		bytesRead, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			return fmt.Errorf("read endpoint reply: %w", err)
		}
		reply := &envelope.Envelope{}
		if err := reply.UnmarshalBinary(buf[:bytesRead]); err != nil {
			continue
		}
		if err := reply.ValidateBinary(); err != nil {
			continue
		}
		if reply.Type != envelope.ENDPOINT_REPLY {
			// Serve is not running yet, so process the packet here instead
			// of dropping it during the discovery window.
			s.handleDatagram(remote, buf[:bytesRead])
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
	s.advertised.Store(copied)
	return nil
}

// endpointID fingerprints the advertised endpoint when configured, otherwise
// the local endpoint as seen by remote.
func (s *Server) endpointID(remote *net.UDPAddr) [16]byte {
	if advertised := s.advertised.Load(); advertised != nil {
		return envelope.Fingerprint(advertised.String())
	}
	local := s.localAddressFor(remote)
	return envelope.Fingerprint(local.String())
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
	if err := s.sendPayload(remote, envelope.ENDPOINT_REPLY, payload); err != nil {
		log.Error("failed to send endpoint reply", "remote", remote.String(), "error", err)
		return
	}
	log.Debug("endpoint reply sent", "remote", remote.String(), "endpoint", remote.String())
}
