package upnp

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseHeaders(t *testing.T) {
	headers := parseHeaders("HTTP/1.1 200 OK\r\nLOCATION: http://192.0.2.1/desc.xml\r\nST: x\r\n")
	if got := headers["location"]; got != "http://192.0.2.1/desc.xml" {
		t.Fatalf("location = %q", got)
	}
}

func TestFindService(t *testing.T) {
	gatewayDevice := device{
		Devices: []device{{
			Services: []service{{
				ServiceType: "urn:schemas-upnp-org:service:WANIPConnection:1",
				ControlURL:  "/ctl/IPConn",
			}},
		}},
	}
	serviceType, control := findService(gatewayDevice)
	if serviceType == "" || control != "/ctl/IPConn" {
		t.Fatalf("service = %q %q", serviceType, control)
	}
}

func TestFetchService(t *testing.T) {
	const description = `<?xml version="1.0"?>
<root><device><deviceType>InternetGatewayDevice</deviceType>
<deviceList><device><serviceList><service>
<serviceType>urn:schemas-upnp-org:service:WANPPPConnection:1</serviceType>
<controlURL>/ctl/PPP</controlURL>
</service></serviceList></device></deviceList>
</device></root>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/desc.xml" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(description))
	}))
	defer server.Close()

	serviceType, control, err := fetchService(server.URL+"/desc.xml", time.Second)
	if err != nil {
		t.Fatalf("fetchService: %v", err)
	}
	if serviceType != "urn:schemas-upnp-org:service:WANPPPConnection:1" ||
		control.String() != server.URL+"/ctl/PPP" {
		t.Fatalf("service = %q %v", serviceType, control)
	}
}

func TestElementText(t *testing.T) {
	body := []byte(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Response xmlns:u="urn:x"><NewExternalIPAddress>203.0.113.10</NewExternalIPAddress></u:Response></s:Body></s:Envelope>`)
	if got := elementText(body, "NewExternalIPAddress"); got != "203.0.113.10" {
		t.Fatalf("element text = %q", got)
	}
}

func TestPublicIP(t *testing.T) {
	cases := map[string]bool{
		"203.0.113.10": true,
		"192.0.2.1":    true,
		"10.0.0.1":     false,
		"100.64.0.1":   false,
		"127.0.0.1":    false,
		"0.0.0.0":      false,
		"224.0.0.1":    false,
		"2001:db8::1":  true,
		"ff02::1":      false,
	}
	for input, want := range cases {
		ip := net.ParseIP(input)
		if ip == nil {
			t.Fatalf("invalid test IP %q", input)
		}
		if got := publicIP(ip); got != want {
			t.Errorf("publicIP(%s) = %v, want %v", input, got, want)
		}
	}
}

func TestMapUDPRejectsInvalidPorts(t *testing.T) {
	if _, err := MapUDP(0, 0, time.Second); err == nil {
		t.Fatal("zero local port must fail")
	}
	if _, err := MapUDP(1, 70000, time.Second); err == nil {
		t.Fatal("invalid external port must fail")
	}
}
