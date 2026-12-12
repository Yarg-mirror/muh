package server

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
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, false
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port == 0 || port > 65535 {
		return nil, false
	}
	addr := &net.UDPAddr{IP: ip, Port: port}
	if !validPeerTarget(addr) {
		return nil, false
	}
	return addr, true
}

// considerObservedEndpoint adopts a public observed endpoint as the
// advertised endpoint unless locked (UPnP). Private, loopback and
// invalid values are ignored silently; last valid value wins.
func (s *Server) considerObservedEndpoint(observed string) {
	if s.endpointLocked.Load() || observed == "" {
		return
	}
	addr, ok := parseObservedEndpoint(observed)
	if !ok || addr.IP.IsPrivate() || addr.IP.IsLoopback() {
		return
	}
	if sameEndpoint(s.advertised.Load(), addr) {
		return
	}
	s.advertised.Store(copyUDPAddr(addr))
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
