package mesh

import (
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
)

// advertisedEndpoint couples the advertised address with its lock
// flag so both are replaced by a single atomic store: the locked
// state can never be observed apart from its address.
type advertisedEndpoint struct {
	addr   *net.UDPAddr
	locked bool
}

// SetAdvertise sets the public endpoint used in envelope fingerprints. It is
// for nodes behind a NAT, a 1:1 NAT or a container port mapping.
// A previously locked endpoint stays locked.
func (s *Server) SetAdvertise(endpoint string) error {
	addr, err := resolvePeerTarget(endpoint)
	if err != nil {
		return err
	}
	locked := false
	if current := s.advertised.Load(); current != nil {
		locked = current.locked
	}
	s.advertised.Store(&advertisedEndpoint{addr: copyUDPAddr(addr), locked: locked})
	return nil
}

// SetLockedAdvertise sets the advertised endpoint and locks it against
// observed-endpoint adoption (UPnP-published endpoint).
func (s *Server) SetLockedAdvertise(endpoint string) error {
	addr, err := resolvePeerTarget(endpoint)
	if err != nil {
		return err
	}
	s.advertised.Store(&advertisedEndpoint{addr: copyUDPAddr(addr), locked: true})
	return nil
}

// advertisedAddr returns the advertised address, or nil when none.
func (s *Server) advertisedAddr() *net.UDPAddr {
	current := s.advertised.Load()
	if current == nil {
		return nil
	}
	return current.addr
}

// AdvertisedEndpoint returns the advertised endpoint, or "" when none.
func (s *Server) AdvertisedEndpoint() string {
	addr := s.advertisedAddr()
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
	if advertised := s.advertisedAddr(); advertised != nil {
		return envelope.Fingerprint(advertised.String())
	}
	local := s.localAddressFor(remote)
	return envelope.Fingerprint(local.String())
}
