// Package upnp implements the small subset of UPnP IGD needed to map the
// uchat UDP listener through a home gateway.
package upnp

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	ssdpAddress    = "239.255.255.250:1900"
	ssdpSearch     = "urn:schemas-upnp-org:device:InternetGatewayDevice:1"
	mappingDesc    = "uchat"
	defaultTimeout = 2 * time.Second
	maxDescription = 1 << 20
)

// Mapping describes an active UDP port mapping.
type Mapping struct {
	controlURL   *url.URL
	serviceType  string
	externalIP   string
	externalPort int
	internalPort int
	internalIP   string
	httpClient   *http.Client
}

// ExternalEndpoint returns the public IP:port of the mapping.
func (m *Mapping) ExternalEndpoint() string {
	return net.JoinHostPort(m.externalIP, strconv.Itoa(m.externalPort))
}

// Close removes the mapping from the gateway.
func (m *Mapping) Close() error {
	_, err := m.soap("DeletePortMapping", []argument{
		{"NewRemoteHost", ""},
		{"NewExternalPort", strconv.Itoa(m.externalPort)},
		{"NewProtocol", "UDP"},
	})
	return err
}

// MapUDP discovers an Internet Gateway Device and maps a public UDP port to
// localPort. An externalPort of 0 uses localPort.
func MapUDP(localPort, externalPort int, timeout time.Duration) (*Mapping, error) {
	if localPort <= 0 || localPort > 65535 {
		return nil, fmt.Errorf("invalid local port %d", localPort)
	}
	if externalPort == 0 {
		externalPort = localPort
	}
	if externalPort <= 0 || externalPort > 65535 {
		return nil, fmt.Errorf("invalid external port %d", externalPort)
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}

	location, gateway, err := discover(timeout)
	if err != nil {
		return nil, err
	}
	service, base, err := fetchService(location, timeout)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: timeout}
	m := &Mapping{
		controlURL:   base,
		serviceType:  service,
		externalPort: externalPort,
		internalPort: localPort,
		httpClient:   client,
	}
	externalIP, err := m.externalAddress()
	if err != nil {
		return nil, err
	}
	if !publicIP(net.ParseIP(externalIP)) {
		return nil, fmt.Errorf("UPnP external address %q is not public", externalIP)
	}
	m.externalIP = externalIP
	internalIP, err := localAddress(gateway)
	if err != nil {
		return nil, err
	}
	m.internalIP = internalIP
	if err := m.addMapping(); err != nil {
		return nil, err
	}
	return m, nil
}

type argument struct {
	name  string
	value string
}

type service struct {
	ServiceType string `xml:"serviceType"`
	ControlURL  string `xml:"controlURL"`
}

type device struct {
	DeviceType string    `xml:"deviceType"`
	Services   []service `xml:"serviceList>service"`
	Devices    []device  `xml:"deviceList>device"`
}

type rootDevice struct {
	Device device `xml:"device"`
}

func discover(timeout time.Duration) (string, net.IP, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return "", nil, fmt.Errorf("listen for SSDP: %w", err)
	}
	defer conn.Close()
	dst, err := net.ResolveUDPAddr("udp4", ssdpAddress)
	if err != nil {
		return "", nil, fmt.Errorf("resolve SSDP: %w", err)
	}
	request := "M-SEARCH * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"MAN: \"ssdp:discover\"\r\n" +
		"MX: 1\r\n" +
		"ST: " + ssdpSearch + "\r\n\r\n"
	if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return "", nil, fmt.Errorf("set SSDP write deadline: %w", err)
	}
	if _, err := conn.WriteToUDP([]byte(request), dst); err != nil {
		return "", nil, fmt.Errorf("send SSDP search: %w", err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return "", nil, fmt.Errorf("set SSDP read deadline: %w", err)
	}
	buf := make([]byte, 4096)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			return "", nil, fmt.Errorf("read SSDP response: %w", err)
		}
		headers := parseHeaders(string(buf[:n]))
		location := headers["location"]
		if location == "" {
			continue
		}
		return location, remote.IP, nil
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

func findService(d device) (string, string) {
	for _, s := range d.Services {
		if strings.Contains(s.ServiceType, "WANIPConnection") ||
			strings.Contains(s.ServiceType, "WANPPPConnection") {
			return s.ServiceType, s.ControlURL
		}
	}
	for _, child := range d.Devices {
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

func (m *Mapping) externalAddress() (string, error) {
	body, err := m.soap("GetExternalIPAddress", nil)
	if err != nil {
		return "", err
	}
	value := elementText(body, "NewExternalIPAddress")
	if value == "" {
		return "", errors.New("UPnP gateway returned no external address")
	}
	return value, nil
}

func (m *Mapping) addMapping() error {
	_, err := m.soap("AddPortMapping", []argument{
		{"NewRemoteHost", ""},
		{"NewExternalPort", strconv.Itoa(m.externalPort)},
		{"NewProtocol", "UDP"},
		{"NewInternalPort", strconv.Itoa(m.internalPort)},
		{"NewInternalClient", m.internalIP},
		{"NewEnabled", "1"},
		{"NewPortMappingDescription", mappingDesc},
		{"NewLeaseDuration", "0"},
	})
	if err != nil {
		return fmt.Errorf("add UPnP mapping: %w", err)
	}
	return nil
}

func (m *Mapping) soap(action string, args []argument) ([]byte, error) {
	var body bytes.Buffer
	body.WriteString(`<?xml version="1.0"?>`)
	body.WriteString(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" `)
	body.WriteString(`s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`)
	body.WriteString(`<s:Body><u:` + action + ` xmlns:u="` + m.serviceType + `">`)
	for _, arg := range args {
		body.WriteString("<" + arg.name + ">")
		xml.EscapeText(&body, []byte(arg.value))
		body.WriteString("</" + arg.name + ">")
	}
	body.WriteString("</u:" + action + "></s:Body></s:Envelope>")

	req, err := http.NewRequest(http.MethodPost, m.controlURL.String(),
		bytes.NewReader(body.Bytes()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+m.serviceType+"#"+action+`"`)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	response, err := io.ReadAll(io.LimitReader(resp.Body, maxDescription))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("UPnP SOAP %s status %d", action, resp.StatusCode)
	}
	return response, nil
}

func elementText(body []byte, name string) string {
	dec := xml.NewDecoder(bytes.NewReader(body))
	for {
		token, err := dec.Token()
		if err != nil {
			return ""
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != name {
			continue
		}
		var value string
		if err := dec.DecodeElement(&value, &start); err != nil {
			return ""
		}
		return strings.TrimSpace(value)
	}
}
