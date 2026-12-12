package server

import (
	crand "crypto/rand"
	"fmt"
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

// DiscoverEndpoint asks a public uchat node for the source endpoint it
// observes and uses it as the advertised endpoint.
func (s *Server) DiscoverEndpoint(observer string) error {
	if s.isServing() {
		return fmt.Errorf("endpoint discovery requires Serve to be stopped")
	}
	addr, err := resolvePeerTarget(observer)
	if err != nil {
		return err
	}
	nonce, err := randomNonce()
	if err != nil {
		return err
	}
	if err := s.sendEndpointQuery(addr, nonce); err != nil {
		return err
	}
	return s.awaitEndpointReply(addr, nonce)
}

func randomNonce() ([envelope.EndpointNonceSize]byte, error) {
	var nonce [envelope.EndpointNonceSize]byte
	if _, err := crand.Read(nonce[:]); err != nil {
		return nonce, fmt.Errorf("generate discovery nonce: %w", err)
	}
	return nonce, nil
}

func (s *Server) sendEndpointQuery(addr *net.UDPAddr, nonce [envelope.EndpointNonceSize]byte) error {
	env := envelope.New(envelope.ENDPOINT_QUERY)
	env.Payload = envelope.EncodeEndpointQuery(nonce)
	data, err := s.encodeEnvelope(addr, env)
	if err != nil {
		return fmt.Errorf("encode endpoint query: %w", err)
	}
	if _, err := s.Conn.WriteToUDP(data, addr); err != nil {
		return fmt.Errorf("send endpoint query: %w", err)
	}
	return nil
}

// readDiscoveryPacket reads one datagram and processes it during
// discovery. It reports done once the advertised endpoint is set.
func (s *Server) readDiscoveryPacket(buffer []byte, addr *net.UDPAddr, nonce [envelope.EndpointNonceSize]byte) (bool, error) {
	bytesRead, remote, err := s.Conn.ReadFromUDP(buffer)
	if err != nil {
		return false, fmt.Errorf("read endpoint reply: %w", err)
	}
	return s.processDiscoveryPacket(remote, buffer[:bytesRead], addr, nonce)
}

func (s *Server) awaitEndpointReply(addr *net.UDPAddr, nonce [envelope.EndpointNonceSize]byte) error {
	if err := s.Conn.SetReadDeadline(time.Now().Add(endpointDiscoveryTimeout)); err != nil {
		return fmt.Errorf("set discovery deadline: %w", err)
	}
	defer s.Conn.SetReadDeadline(time.Time{})

	buf := make([]byte, maxUDPPayload)
	for {
		done, err := s.readDiscoveryPacket(buf, addr, nonce)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
}

// decodeDiscoveryReply parses and validates one datagram during
// discovery. It reports false for undecodable or invalid packets.
func decodeDiscoveryReply(data []byte) (*envelope.Envelope, bool) {
	reply := &envelope.Envelope{}
	if err := reply.UnmarshalBinary(data); err != nil {
		return nil, false
	}
	if err := reply.ValidateBinary(); err != nil {
		return nil, false
	}
	return reply, true
}

// processDiscoveryPacket handles one datagram during discovery. It reports
// done=true once our advertised endpoint has been set from a valid reply.
func (s *Server) processDiscoveryPacket(remote *net.UDPAddr, data []byte, addr *net.UDPAddr, nonce [envelope.EndpointNonceSize]byte) (bool, error) {
	reply, ok := decodeDiscoveryReply(data)
	if !ok {
		return false, nil
	}
	if reply.Type != envelope.ENDPOINT_REPLY {
		// Serve is not running yet, so process the packet here instead
		// of dropping it during the discovery window.
		s.handleDatagram(remote, data)
		return false, nil
	}
	if !sameEndpoint(remote, addr) {
		return false, nil
	}
	endpoint, ok := endpointFromReply(reply.Payload, nonce)
	if !ok {
		return false, nil
	}
	return true, s.SetAdvertise(endpoint)
}

func endpointFromReply(payload []byte, nonce [envelope.EndpointNonceSize]byte) (string, bool) {
	gotNonce, endpoint, err := envelope.DecodeEndpointReply(payload)
	if err != nil || gotNonce != nonce {
		return "", false
	}
	observed, err := net.ResolveUDPAddr("udp", endpoint)
	if err != nil || !validPeerTarget(observed) {
		return "", false
	}
	return observed.String(), true
}

// SetAdvertise sets the public endpoint used in envelope fingerprints. It is
// for nodes behind a NAT, a 1:1 NAT or a container port mapping.
func (s *Server) SetAdvertise(endpoint string) error {
	addr, err := resolvePeerTarget(endpoint)
	if err != nil {
		return err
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
		log.Error("failed to encode endpoint reply", "remote", remote.String(), "error", err)
		return
	}
	s.sendPayload(remote, envelope.ENDPOINT_REPLY, payload)
}
