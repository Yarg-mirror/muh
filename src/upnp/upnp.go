// Package upnp implements the small subset of UPnP IGD needed to map the
// uchat UDP listener through a home gateway.
package upnp

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	DefaultTimeout = 2 * time.Second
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
		timeout = DefaultTimeout
	}

	responders, err := startDiscovery(timeout)
	if err != nil {
		return nil, err
	}
	defer responders.Close()

	var lastErr error
	for {
		candidate, err := responders.next()
		if err != nil {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, err
		}
		mapping, err := mapCandidate(localPort, externalPort, timeout, candidate)
		if err == nil {
			return mapping, nil
		}
		lastErr = err
	}
}

// mapCandidate tries one SSDP responder and returns a working mapping.
func mapCandidate(localPort, externalPort int, timeout time.Duration,
	candidate gatewayCandidate) (*Mapping, error) {
	service, base, err := fetchService(candidate.location, timeout)
	if err != nil {
		return nil, err
	}
	mapping := &Mapping{
		controlURL:   base,
		serviceType:  service,
		externalPort: externalPort,
		internalPort: localPort,
		httpClient:   &http.Client{Timeout: timeout},
	}
	externalIP, err := mapping.externalAddress()
	if err != nil {
		return nil, err
	}
	if !publicIP(net.ParseIP(externalIP)) {
		return nil, fmt.Errorf("UPnP external address %q is not public", externalIP)
	}
	mapping.externalIP = externalIP
	internalIP, err := localAddress(candidate.gateway)
	if err != nil {
		return nil, err
	}
	mapping.internalIP = internalIP
	if err := mapping.addMapping(); err != nil {
		return nil, err
	}
	return mapping, nil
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
