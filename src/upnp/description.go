package upnp

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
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

// readLimited reads at most limit bytes, erroring when the body exceeds it
// instead of silently truncating at exactly limit.
func readLimited(body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response exceeds %d bytes", limit)
	}
	return data, nil
}

// fetchUPnPBody GETs a description document and reads it bounded.
func fetchUPnPBody(location string, timeout time.Duration) ([]byte, error) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(location)
	if err != nil {
		return nil, fmt.Errorf("fetch UPnP description: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("UPnP description status %d", resp.StatusCode)
	}
	body, err := readLimited(resp.Body, maxDescription)
	if err != nil {
		return nil, fmt.Errorf("read UPnP description: %w", err)
	}
	return body, nil
}

// fetchUPnPDescription fetches and parses the UPnP device description XML.
func fetchUPnPDescription(location string, timeout time.Duration) (*rootDevice, *url.URL, error) {
	base, err := url.Parse(location)
	if err != nil {
		return nil, nil, fmt.Errorf("parse UPnP location: %w", err)
	}
	body, err := fetchUPnPBody(location, timeout)
	if err != nil {
		return nil, nil, err
	}
	var doc rootDevice
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse UPnP description: %w", err)
	}
	return &doc, base, nil
}

// extractServiceInfo finds the WAN service and builds the control URL.
func extractServiceInfo(doc *rootDevice, base *url.URL) (string, *url.URL, error) {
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

// fetchService fetches the UPnP description and extracts the WAN service info.
func fetchService(location string, timeout time.Duration) (string, *url.URL, error) {
	doc, base, err := fetchUPnPDescription(location, timeout)
	if err != nil {
		return "", nil, err
	}
	return extractServiceInfo(doc, base)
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
