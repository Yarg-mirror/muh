package upnp

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	ssdpAddress    = "239.255.255.250:1900"
	ssdpSearch     = "urn:schemas-upnp-org:device:InternetGatewayDevice:1"
	mappingDesc    = "uchat"
	maxDescription = 1 << 20
	discoveryDrain = 100 * time.Millisecond
)

type rootDevice struct {
	Device device `xml:"device"`
}

type device struct {
	DeviceType string    `xml:"deviceType"`
	Services   []service `xml:"serviceList>service"`
	Devices    []device  `xml:"deviceList>device"`
}

type service struct {
	ServiceType string `xml:"serviceType"`
	ControlURL  string `xml:"controlURL"`
}

// defaultRouteIP returns the local IPv4 address chosen for the default route.
// A UDP dial performs only a route lookup, so no packet is sent.
func defaultRouteIP() net.IP {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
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

// startDiscovery sends an SSDP M-SEARCH and returns a reader for the
// responders received before deadline.
func startDiscovery(timeout time.Duration) (*discovery, error) {
	localIP := defaultRouteIP()
	if localIP == nil {
		localIP = net.IPv4zero
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: localIP, Port: 0})
	if err != nil {
		return nil, fmt.Errorf("listen for SSDP: %w", err)
	}
	dst, err := net.ResolveUDPAddr("udp4", ssdpAddress)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("resolve SSDP: %w", err)
	}
	request := "M-SEARCH * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: 1\r\n" +
		"ST: " + ssdpSearch + "\r\n\r\n"
	if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("set SSDP write deadline: %w", err)
	}
	if _, err := conn.WriteToUDP([]byte(request), dst); err != nil {
		conn.Close()
		return nil, fmt.Errorf("send SSDP search: %w", err)
	}
	return &discovery{
		conn:     conn,
		deadline: time.Now().Add(timeout),
		buffer:   make([]byte, 4096),
	}, nil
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

// next returns the next responder with a LOCATION header.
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
		headers[strings.ToLower(strings.TrimSpace(key))] =
			strings.TrimSpace(value)
	}
	return headers
}

func fetchService(location string, timeout time.Duration) (string, *url.URL, error) {
	base, err := url.Parse(location)
	if err != nil {
		return "", nil, fmt.Errorf("parse UPnP location: %w", err)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(location)
	if err != nil {
		return "", nil, fmt.Errorf("fetch UPnP description: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("UPnP description status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDescription))
	if err != nil {
		return "", nil, fmt.Errorf("read UPnP description: %w", err)
	}
	var doc rootDevice
	if err := xml.Unmarshal(body, &doc); err != nil {
		return "", nil, fmt.Errorf("parse UPnP description: %w", err)
	}
	serviceType, control := findService(doc.Device)
	if control == "" {
		return "", nil, errors.New("UPnP WAN connection service not found")
	}
	controlURL, err := base.Parse(control)
	if err != nil {
		return "", nil, fmt.Errorf("parse UPnP control URL: %w", err)
	}
	return serviceType, controlURL, nil
}

func findService(device device) (string, string) {
	for _, service := range device.Services {
		if strings.Contains(service.ServiceType, "WANIPConnection") ||
			strings.Contains(service.ServiceType, "WANPPPConnection") {
			return service.ServiceType, service.ControlURL
		}
	}
	for _, child := range device.Devices {
		if serviceType, control := findService(child); control != "" {
			return serviceType, control
		}
	}
	return "", ""
}

func localAddress(gateway net.IP) (string, error) {
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: gateway, Port: 1900})
	if err != nil {
		return "", fmt.Errorf("resolve local UPnP address: %w", err)
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local.IP == nil {
		return "", errors.New("UPnP local address unavailable")
	}
	return local.IP.String(), nil
}

func publicIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsUnspecified() ||
		ip.IsLoopback() || ip.IsMulticast() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil &&
		ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return false // RFC 6598 carrier-grade NAT
	}
	return true
}
