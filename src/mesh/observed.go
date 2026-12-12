package mesh

import (
	"net"
	"strconv"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

// ObservedEndpoint is a numeric ip:port endpoint observed from a
// remote peer, syntactically valid as a peer target. Whether it
// may be adopted as advertised is a separate policy (Public).
type ObservedEndpoint struct {
	addr *net.UDPAddr
}

// String returns the endpoint text, empty for the zero value.
func (endpoint ObservedEndpoint) String() string {
	if endpoint.addr == nil {
		return ""
	}
	return endpoint.addr.String()
}

// Public reports whether the endpoint is neither private nor loopback.
func (endpoint ObservedEndpoint) Public() bool {
	return !endpoint.addr.IP.IsPrivate() && !endpoint.addr.IP.IsLoopback()
}

// parseObservedEndpoint parses a numeric ip:port observed endpoint.
// DNS names are rejected: only literal IPs are accepted.
func parseObservedEndpoint(text string) (ObservedEndpoint, bool) {
	host, portText, err := net.SplitHostPort(text)
	if err != nil {
		return ObservedEndpoint{}, false
	}
	ipAddr := net.ParseIP(host)
	if ipAddr == nil {
		return ObservedEndpoint{}, false
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port == 0 || port > maxPort {
		return ObservedEndpoint{}, false
	}
	addr := &net.UDPAddr{IP: ipAddr, Port: port}
	if !validPeerTarget(addr) {
		return ObservedEndpoint{}, false
	}
	return ObservedEndpoint{addr: addr}, true
}

// considerObservedEndpoint adopts a public observed endpoint as the
// advertised endpoint unless locked (UPnP). Private, loopback and
// invalid values are ignored silently; last valid value wins.
//
// The tolerance is deliberate and decided (2026-12-12, proposition
// ETATS_REPRESENTABLES #16b): an unparseable, private or loopback
// observed value is never adopted and never grounds to reject the
// datagram. Peers on a LAN or behind double NAT legitimately
// report private observed endpoints, and identity is proven by
// signature, not by the observed address. Do not tighten this
// into a rejection without a concrete interoperability reason.
func (s *Server) considerObservedEndpoint(observed string) {
	if current := s.advertised.Load(); current != nil && current.locked {
		return
	}
	if observed == "" {
		return
	}
	endpoint, ok := parseObservedEndpoint(observed)
	if !ok || !endpoint.Public() {
		return
	}
	if sameEndpoint(s.advertisedAddr(), endpoint.addr) {
		return
	}
	s.advertised.Store(&advertisedEndpoint{addr: copyUDPAddr(endpoint.addr)})
	if s.observedLogged.CompareAndSwap(false, true) {
		log.Info("observed endpoint adopted", "endpoint", endpoint.String())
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
