package mesh

import (
	"net"
	"net/netip"
)

// endpointKey canonicalizes addr as a comparable map key: the IP
// is unmapped (IPv4-in-IPv6 equals IPv4) and the zone is dropped,
// matching sameEndpoint equality. The zero AddrPort marks an
// unusable address (nil or non-IP), which no valid peer carries.
func endpointKey(addr *net.UDPAddr) netip.AddrPort {
	if addr == nil {
		return netip.AddrPort{}
	}
	ip, ok := netip.AddrFromSlice(addr.IP)
	if !ok {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(ip.Unmap(), uint16(addr.Port))
}

// endpointKeyFromString parses an ip:port string into its canonical key.
func endpointKeyFromString(text string) (netip.AddrPort, bool) {
	addr, err := net.ResolveUDPAddr("udp", text)
	if err != nil || addr == nil {
		return netip.AddrPort{}, false
	}
	return endpointKey(addr), true
}

func (s *Server) isSelf(addr *net.UDPAddr) bool {
	local, ok := s.Conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.Port != local.Port {
		return false
	}
	if local.IP != nil && !local.IP.IsUnspecified() {
		return local.IP.Equal(addr.IP)
	}
	if addr.IP.IsLoopback() {
		return true
	}
	src := s.localAddressFor(addr)
	return src != nil && src.IP.Equal(addr.IP) && src.Port == addr.Port
}

func sameEndpoint(first, second *net.UDPAddr) bool {
	return first != nil && second != nil && first.IP.Equal(second.IP) && first.Port == second.Port
}

// routedSourceFor returns the local address the routing table selects
// to reach remote, or nil when it cannot be determined.
func routedSourceFor(remote *net.UDPAddr) *net.UDPAddr {
	conn, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		return nil
	}
	defer conn.Close()
	source, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return nil
	}
	return source
}

// localAddressFor returns the local address used to reach remote. When the
// listener is bound to a wildcard address, it asks the routing table.
func (s *Server) localAddressFor(remote *net.UDPAddr) *net.UDPAddr {
	local, ok := s.Conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return remote
	}
	if local.IP != nil && !local.IP.IsUnspecified() {
		return local
	}
	source := routedSourceFor(remote)
	if source == nil {
		return local
	}
	return &net.UDPAddr{
		IP:   source.IP,
		Port: local.Port,
		Zone: local.Zone,
	}
}

// invalidPeerTarget returns the refusal reason for addr, or an empty string
// when addr can be used as a destination.
func invalidPeerTarget(addr *net.UDPAddr) string {
	if addr == nil {
		return "nil_address"
	}
	if addr.IP == nil {
		return "missing_ip"
	}
	if addr.Port == 0 {
		return "port_zero"
	}
	for _, rule := range invalidPeerIPRules {
		if rule.reject(addr.IP) {
			return rule.name
		}
	}
	return ""
}

func validPeerTarget(addr *net.UDPAddr) bool {
	return invalidPeerTarget(addr) == ""
}
