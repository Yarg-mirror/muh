// Package upnp implements the small subset of UPnP IGD needed to map the
// uchat UDP listener through a home gateway.
package upnp

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"
)

const (
	DefaultTimeout = 2 * time.Second
	maxPort        = 65535
)

// Mapping describes an active UDP port mapping.
type Mapping struct {
	controlURL   *url.URL
	serviceType  string
	externalAddr netip.Addr
	externalPort uint16
	internalPort uint16
	internalAddr netip.Addr
	httpClient   *http.Client
	closed       bool
}

// ExternalEndpoint returns the public IP:port of the mapping.
func (m *Mapping) ExternalEndpoint() netip.AddrPort {
	return netip.AddrPortFrom(m.externalAddr, m.externalPort)
}

// Close removes the mapping from the gateway.
func (m *Mapping) Close() error {
	if m.closed {
		return nil
	}
	m.closed = true
	_, err := m.soap("DeletePortMapping", []argument{
		{"NewRemoteHost", ""},
		{"NewExternalPort", strconv.Itoa(int(m.externalPort))},
		{"NewProtocol", "UDP"},
	})
	return err
}

// Refresh re-creates the port mapping (AddPortMapping is idempotent
// on the gateway) and re-reads the external address, returning the
// current external endpoint. A non-public address is rejected and
// the previous endpoint is kept.
func (m *Mapping) Refresh() (netip.AddrPort, error) {
	if m.closed {
		return netip.AddrPort{}, fmt.Errorf("refresh closed UPnP mapping")
	}
	if err := m.addMapping(); err != nil {
		return netip.AddrPort{}, err
	}
	externalAddr, err := m.externalAddress()
	if err != nil {
		return netip.AddrPort{}, err
	}
	if !publicIP(externalAddr) {
		return netip.AddrPort{}, fmt.Errorf("UPnP external address %q is not public", externalAddr.String())
	}
	m.externalAddr = externalAddr
	return m.ExternalEndpoint(), nil
}

// MapUDP discovers an Internet Gateway Device and maps a public UDP port to
// localPort. An externalPort of 0 uses localPort.
func MapUDP(localPort, externalPort int, timeout time.Duration) (*Mapping, error) {
	validatedPort, timeout, err := validateMapPorts(localPort, externalPort, timeout)
	if err != nil {
		return nil, err
	}
	responders, err := startDiscovery(timeout)
	if err != nil {
		return nil, err
	}
	defer responders.Close()
	return firstMapping(responders, uint16(localPort), validatedPort, timeout)
}

func validateMapPorts(localPort, externalPort int, timeout time.Duration) (uint16, time.Duration, error) {
	if localPort <= 0 || localPort > maxPort {
		return 0, 0, fmt.Errorf("invalid local port %d", localPort)
	}
	if externalPort == 0 {
		externalPort = localPort
	}
	if externalPort <= 0 || externalPort > maxPort {
		return 0, 0, fmt.Errorf("invalid external port %d", externalPort)
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return uint16(externalPort), timeout, nil
}

func firstMapping(responders *discovery, localPort, externalPort uint16, timeout time.Duration) (*Mapping, error) {
	var lastErr error
	for {
		candidate, err := responders.next()
		if err != nil && lastErr != nil {
			return nil, lastErr
		}
		if err != nil {
			return nil, err
		}
		mapping, err := mapCandidate(localPort, externalPort, timeout, candidate)
		if err == nil {
			return mapping, nil
		}
		lastErr = err
	}
}

func mapCandidate(localPort, externalPort uint16, timeout time.Duration,
	candidate gatewayCandidate,
) (*Mapping, error) {
	mapping, err := gatewayMapping(localPort, externalPort, timeout, candidate)
	if err != nil {
		return nil, err
	}
	internalIP, err := localAddress(candidate.gateway)
	if err != nil {
		return nil, err
	}
	mapping.internalAddr = internalIP
	if err := mapping.addMapping(); err != nil {
		return nil, err
	}
	return mapping, nil
}

func newGatewayMapping(service string, base *url.URL, localPort, externalPort uint16, timeout time.Duration) *Mapping {
	return &Mapping{
		controlURL:   base,
		serviceType:  service,
		externalPort: externalPort,
		internalPort: localPort,
		httpClient:   &http.Client{Timeout: timeout},
	}
}

func gatewayMapping(localPort, externalPort uint16, timeout time.Duration,
	candidate gatewayCandidate,
) (*Mapping, error) {
	service, base, err := fetchService(candidate.location, timeout)
	if err != nil {
		return nil, err
	}
	mapping := newGatewayMapping(service, base, localPort, externalPort, timeout)
	externalAddr, err := mapping.externalAddress()
	if err != nil {
		return nil, err
	}
	if !publicIP(externalAddr) {
		return nil, fmt.Errorf("UPnP external address %q is not public", externalAddr.String())
	}
	mapping.externalAddr = externalAddr
	return mapping, nil
}

func (m *Mapping) externalAddress() (netip.Addr, error) {
	body, err := m.soap("GetExternalIPAddress", nil)
	if err != nil {
		return netip.Addr{}, err
	}
	value := elementText(body, "NewExternalIPAddress")
	if value == "" {
		return netip.Addr{}, errors.New("UPnP gateway returned no external address")
	}
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("parse UPnP external address %q: %w", value, err)
	}
	return addr, nil
}

func (m *Mapping) addMapping() error {
	_, err := m.soap("AddPortMapping", []argument{
		{"NewRemoteHost", ""},
		{"NewExternalPort", strconv.Itoa(int(m.externalPort))},
		{"NewProtocol", "UDP"},
		{"NewInternalPort", strconv.Itoa(int(m.internalPort))},
		{"NewInternalClient", m.internalAddr.String()},
		{"NewEnabled", "1"},
		{"NewPortMappingDescription", mappingDesc},
		{"NewLeaseDuration", "0"},
	})
	if err != nil {
		return fmt.Errorf("add UPnP mapping: %w", err)
	}
	return nil
}
