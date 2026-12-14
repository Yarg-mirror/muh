package upnp

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	ssdpPort       = 1900
	ssdpAddress    = "239.255.255.250:1900"
	ssdpSearch     = "urn:schemas-upnp-org:device:InternetGatewayDevice:1"
	ssdpMX         = 1
	ssdpBufferSize = 4096
	// TEST-NET-1, documentation range; never routed
	routeProbeAddr = "192.0.2.1:9"
	mappingDesc    = "uchat"
	maxDescription = 1 << 20
	discoveryDrain = 100 * time.Millisecond
)

// defaultRouteIP returns the local IPv4 address chosen for the default route.
// A UDP dial performs only a route lookup, so no packet is sent.
func defaultRouteIP() net.IP {
	conn, err := net.Dial("udp4", routeProbeAddr)
	if err != nil {
		return nil
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local.IP == nil || local.IP.IsUnspecified() {
		return nil
	}
	return local.IP
}

// gatewayCandidate is one SSDP responder that may expose a WAN service.
type gatewayCandidate struct {
	location string
	gateway  net.IP
}

// discovery owns the SSDP socket and yields responders in arrival order.
type discovery struct {
	conn     *net.UDPConn
	deadline time.Time
	buffer   []byte
}

func createSSDPSocket(localIP net.IP) (*net.UDPConn, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: localIP, Port: 0})
	if err != nil {
		return nil, fmt.Errorf("listen for SSDP: %w", err)
	}
	return conn, nil
}

func sendMSearch(conn *net.UDPConn, dst *net.UDPAddr, timeout time.Duration) error {
	request := "M-SEARCH * HTTP/1.1\r\n" +
		"HOST: " + ssdpAddress + "\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: " + strconv.Itoa(ssdpMX) + "\r\n" +
		"ST: " + ssdpSearch + "\r\n\r\n"
	if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		conn.Close()
		return fmt.Errorf("set SSDP write deadline: %w", err)
	}
	if _, err := conn.WriteToUDP([]byte(request), dst); err != nil {
		conn.Close()
		return fmt.Errorf("send SSDP search: %w", err)
	}
	return nil
}

// newDiscovery creates a discovery reader from a connected socket.
func newDiscovery(conn *net.UDPConn, timeout time.Duration) *discovery {
	return &discovery{
		conn:     conn,
		deadline: time.Now().Add(timeout),
		buffer:   make([]byte, ssdpBufferSize),
	}
}

// startDiscovery sends an SSDP M-SEARCH and returns a reader for the
// responders received before deadline.
func startDiscovery(timeout time.Duration) (*discovery, error) {
	localIP := defaultRouteIP()
	if localIP == nil {
		localIP = net.IPv4zero
	}
	conn, err := createSSDPSocket(localIP)
	if err != nil {
		return nil, err
	}
	dst, err := net.ResolveUDPAddr("udp4", ssdpAddress)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("resolve SSDP: %w", err)
	}
	if err := sendMSearch(conn, dst, timeout); err != nil {
		return nil, err
	}
	return newDiscovery(conn, timeout), nil
}

func (d *discovery) Close() error {
	return d.conn.Close()
}

// readDeadline keeps a short window after the main deadline so responders
// already buffered while a slow candidate was tried are still readable.
func (d *discovery) readDeadline() time.Time {
	if time.Now().After(d.deadline) {
		return time.Now().Add(discoveryDrain)
	}
	return d.deadline
}

func (d *discovery) next() (gatewayCandidate, error) {
	for {
		if err := d.conn.SetReadDeadline(d.readDeadline()); err != nil {
			return gatewayCandidate{}, fmt.Errorf("set SSDP read deadline: %w", err)
		}
		n, remote, err := d.conn.ReadFromUDP(d.buffer)
		if err != nil {
			return gatewayCandidate{}, fmt.Errorf("read SSDP response: %w", err)
		}
		headers := parseHeaders(string(d.buffer[:n]))
		location := headers["location"]
		if location == "" {
			continue
		}
		return gatewayCandidate{
			location: location,
			gateway:  append(net.IP(nil), remote.IP...),
		}, nil
	}
}

func parseHeaders(response string) map[string]string {
	headers := make(map[string]string)
	for _, line := range strings.Split(response, "\r\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		headers[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
	}
	return headers
}

func localAddress(gateway net.IP) (netip.Addr, error) {
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: gateway, Port: ssdpPort})
	if err != nil {
		return netip.Addr{}, fmt.Errorf("resolve local UPnP address: %w", err)
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local.IP == nil {
		return netip.Addr{}, errors.New("UPnP local address unavailable")
	}
	addr, ok := netip.AddrFromSlice(local.IP)
	if !ok {
		return netip.Addr{}, errors.New("UPnP local address unavailable")
	}
	return addr.Unmap(), nil
}

func publicIP(addr netip.Addr) bool {
	if !addr.IsValid() || !addr.IsGlobalUnicast() || addr.IsUnspecified() ||
		addr.IsLoopback() || addr.IsMulticast() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() {
		return false
	}
	if isCGNAT(addr) {
		return false
	}
	return true
}

// isCGNAT reports whether addr is in the RFC 6598 carrier-grade
// NAT shared range 100.64.0.0/10.
func isCGNAT(addr netip.Addr) bool {
	const cgnatFirstOctet = 100
	const cgnatSecondOctetMin = 64
	if !addr.Is4() {
		return false
	}
	ip4 := addr.As4()
	return ip4[0] == cgnatFirstOctet &&
		ip4[1] >= cgnatSecondOctetMin && 127 >= ip4[1]
}
