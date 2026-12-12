package server

import (
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
)

// SetAdvertise sets the public endpoint used in envelope fingerprints. It is
// for nodes behind a NAT, a 1:1 NAT or a container port mapping.
func (s *Server) SetAdvertise(endpoint string) error {
	addr, err := resolvePeerTarget(endpoint)
	if err != nil {
		return err
	}
	s.advertised.Store(copyUDPAddr(addr))
	return nil
}

// SetLockedAdvertise sets the advertised endpoint and locks it against
// observed-endpoint adoption (UPnP-published endpoint).
func (s *Server) SetLockedAdvertise(endpoint string) error {
	addr, err := resolvePeerTarget(endpoint)
	if err != nil {
		return err
	}
	s.endpointLocked.Store(true)
	s.advertised.Store(copyUDPAddr(addr))
	return nil
}

// AdvertisedEndpoint returns the advertised endpoint, or "" when none.
func (s *Server) AdvertisedEndpoint() string {
	addr := s.advertised.Load()
	if addr == nil {
		return ""
	}
	return addr.String()
}

func copyUDPAddr(addr *net.UDPAddr) *net.UDPAddr {
	return &net.UDPAddr{
		IP:   append(net.IP(nil), addr.IP...),
		Port: addr.Port,
		Zone: addr.Zone,
	}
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
