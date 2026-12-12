package mesh

import (
	"net"
	"strconv"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

// parseObservedEndpoint parses a numeric ip:port observed endpoint.
// DNS names are rejected: only literal IPs are accepted.
func parseObservedEndpoint(text string) (*net.UDPAddr, bool) {
	host, portText, err := net.SplitHostPort(text)
	if err != nil {
		return nil, false
	}
	ipAddr := net.ParseIP(host)
	if ipAddr == nil {
		return nil, false
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port == 0 || port > maxPort {
		return nil, false
	}
	addr := &net.UDPAddr{IP: ipAddr, Port: port}
	if !validPeerTarget(addr) {
		return nil, false
	}
	return addr, true
}

// considerObservedEndpoint adopts a public observed endpoint as the
// advertised endpoint unless locked (UPnP). Private, loopback and
// invalid values are ignored silently; last valid value wins.
func (s *Server) considerObservedEndpoint(observed string) {
	if current := s.advertised.Load(); current != nil && current.locked {
		return
	}
	if observed == "" {
		return
	}
	addr, ok := parseObservedEndpoint(observed)
	if !ok || addr.IP.IsPrivate() || addr.IP.IsLoopback() {
		return
	}
	if sameEndpoint(s.advertisedAddr(), addr) {
		return
	}
	s.advertised.Store(&advertisedEndpoint{addr: copyUDPAddr(addr)})
	if s.observedLogged.CompareAndSwap(false, true) {
		log.Info("observed endpoint adopted", "endpoint", addr.String())
	}
}

// observedText returns remote as suffix text, empty when it exceeds
// the observed-suffix bound.
func observedText(remote *net.UDPAddr) string {
	text := remote.String()
	if len(text) > envelope.MaxObservedSize {
		return ""
	}
	return text
}
