package upnp

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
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
		ip, err := netip.ParseAddr(input)
		if err != nil {
			t.Fatalf("invalid test IP %q: %v", input, err)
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

type fakeGateway struct {
	mu         sync.Mutex
	counts     map[string]int
	externalIP string
}

func (g *fakeGateway) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/desc.xml":
			_, _ = io.WriteString(w, `<?xml version="1.0"?>
<root><device><serviceList><service>
<serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType>
<controlURL>/ctl</controlURL>
</service></serviceList></device></root>`)
		case "/ctl":
			body, _ := io.ReadAll(r.Body)
			g.mu.Lock()
			if g.counts == nil {
				g.counts = make(map[string]int)
			}
			for _, action := range []string{"GetExternalIPAddress", "AddPortMapping", "DeletePortMapping"} {
				if strings.Contains(string(body), "<u:"+action) {
					g.counts[action]++
				}
			}
			g.mu.Unlock()
			_, _ = io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Response xmlns:u="urn:x"><NewExternalIPAddress>203.0.113.10</NewExternalIPAddress></u:Response></s:Body></s:Envelope>`)
		default:
			http.NotFound(w, r)
		}
	})
}

func (g *fakeGateway) count(action string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.counts[action]
}

func (g *fakeGateway) setExternalIP(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.externalIP = ip
}

func (g *fakeGateway) currentExternalIP() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.externalIP == "" {
		return "203.0.113.10"
	}
	return g.externalIP
}

func upnpSOAPResponse(externalIP string) string {
	return "\x3cs:Envelope xmlns:s=" +
		"\"http://schemas.xmlsoap.org/soap/envelope/\">\x3cs:Body>" +
		"\x3cu:Response xmlns:u=\"urn:x\">" +
		"\x3cNewExternalIPAddress>" + externalIP +
		"\x3c/NewExternalIPAddress>\x3c/u:Response>" +
		"\x3c/s:Body>\x3c/s:Envelope>"
}

func (g *fakeGateway) countSOAPActions(request *http.Request) {
	body, _ := io.ReadAll(request.Body)
	g.mu.Lock()
	if g.counts == nil {
		g.counts = make(map[string]int)
	}
	actions := []string{
		"GetExternalIPAddress", "AddPortMapping", "DeletePortMapping",
	}
	for _, action := range actions {
		if strings.Contains(string(body), "\x3cu:"+action) {
			g.counts[action]++
		}
	}
	g.mu.Unlock()
}

// handlerWithIP is handler with a mutable external IP, for Refresh
// tests that change the gateway address between calls. Non-/ctl
// paths delegate to handler (descriptor served unchanged).
func (g *fakeGateway) handlerWithIP() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ctl" {
			g.handler().ServeHTTP(w, r)
			return
		}
		g.countSOAPActions(r)
		_, _ = io.WriteString(w, upnpSOAPResponse(g.currentExternalIP()))
	})
}

func TestMapCandidateEndToEnd(t *testing.T) {
	gateway := &fakeGateway{}
	server := httptest.NewServer(gateway.handler())
	defer server.Close()
	candidate := gatewayCandidate{
		location: server.URL + "/desc.xml",
		gateway:  net.IPv4(127, 0, 0, 1),
	}
	mapping, err := mapCandidate(34568, 34568, 2*time.Second, candidate)
	if err != nil {
		t.Fatalf("mapCandidate: %v", err)
	}
	if got := mapping.ExternalEndpoint().String(); got != "203.0.113.10:34568" {
		t.Fatalf("endpoint = %q, want 203.0.113.10:34568", got)
	}
	if mapping.internalAddr.String() != "127.0.0.1" {
		t.Fatalf("internalAddr = %q, want 127.0.0.1", mapping.internalAddr.String())
	}
	if gateway.count("GetExternalIPAddress") != 1 || gateway.count("AddPortMapping") != 1 {
		t.Fatalf("soap counts = %v, want 1 get + 1 add", gateway.counts)
	}
	if err := mapping.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := mapping.Close(); err != nil {
		t.Fatalf("second close: %v, want nil (idempotent)", err)
	}
	if got := gateway.count("DeletePortMapping"); got != 1 {
		t.Fatalf("delete count = %d, want exactly 1 after double Close", got)
	}
}

func mappedFakeGateway(t *testing.T) (*fakeGateway, *Mapping) {
	t.Helper()
	gateway := &fakeGateway{}
	gatewayServer := httptest.NewServer(gateway.handlerWithIP())
	t.Cleanup(gatewayServer.Close)
	candidate := gatewayCandidate{
		location: gatewayServer.URL + "/desc.xml",
		gateway:  net.IPv4(127, 0, 0, 1),
	}
	mapping, err := mapCandidate(34568, 34568, 2*time.Second, candidate)
	if err != nil {
		t.Fatalf("mapCandidate: %v", err)
	}
	return gateway, mapping
}

func TestMappingRefreshReaddsAndReportsNewEndpoint(t *testing.T) {
	gateway, mapping := mappedFakeGateway(t)
	gateway.setExternalIP("203.0.113.99")
	endpoint, err := mapping.Refresh()
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if endpoint.String() != "203.0.113.99:34568" {
		t.Fatalf("endpoint = %v, want 203.0.113.99:34568", endpoint)
	}
	if got := mapping.ExternalEndpoint(); got != endpoint {
		t.Fatalf("ExternalEndpoint = %v, want %v", got, endpoint)
	}
	if gateway.count("GetExternalIPAddress") != 2 {
		t.Fatalf("GetExternalIPAddress count = %d, want 2", gateway.count("GetExternalIPAddress"))
	}
	if gateway.count("AddPortMapping") != 2 {
		t.Fatalf("AddPortMapping count = %d, want 2", gateway.count("AddPortMapping"))
	}
}

func TestMappingRefreshRejectsNonPublicAddress(t *testing.T) {
	gateway, mapping := mappedFakeGateway(t)
	gateway.setExternalIP("192.168.1.50")
	if _, err := mapping.Refresh(); err == nil {
		t.Fatal("refresh with private external address must fail")
	}
	if got := mapping.ExternalEndpoint().String(); got != "203.0.113.10:34568" {
		t.Fatalf("endpoint = %q, want unchanged 203.0.113.10:34568", got)
	}
}

func TestMappingRefreshOnClosedMappingFails(t *testing.T) {
	_, mapping := mappedFakeGateway(t)
	if err := mapping.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := mapping.Refresh(); err == nil {
		t.Fatal("refresh on closed mapping must fail")
	}
}

func TestSOAPFaultTextInError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>Invalid Args</faultstring></s:Fault></s:Body></s:Envelope>`)
	}))
	defer server.Close()
	controlURL, err := url.Parse(server.URL + "/ctl")
	if err != nil {
		t.Fatal(err)
	}
	mapping := &Mapping{controlURL: controlURL, serviceType: "urn:x", httpClient: server.Client()}
	_, err = mapping.soap("AddPortMapping", nil)
	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "Invalid Args") {
		t.Fatalf("soap err = %v, want status 500 + faultstring", err)
	}
}

func TestBuildSOAPBodyEscapesServiceTypeAndValues(t *testing.T) {
	mapping := &Mapping{serviceType: `bad"type`}
	body := string(mapping.buildSOAPBody("AddPortMapping", []argument{{"NewX", "<script>"}}))
	if !strings.Contains(body, `xmlns:u="bad&#34;type"`) {
		t.Fatalf("body = %s, want escaped serviceType attribute", body)
	}
	if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("body = %s, want escaped argument value", body)
	}
}

func TestReadLimited(t *testing.T) {
	if data, err := readLimited(strings.NewReader("hello"), 5); err != nil || string(data) != "hello" {
		t.Fatalf("exact limit data=%q err=%v, want hello,nil", data, err)
	}
	if _, err := readLimited(strings.NewReader("hello!"), 5); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversize err = %v, want exceeds error (no silent truncation)", err)
	}
}

func TestFetchServiceErrors(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		want   string
	}{
		"status":    {http.StatusNotFound, "nope", "404"},
		"malformed": {http.StatusOK, "<root><device>", "parse"},
		"oversize":  {http.StatusOK, strings.Repeat("a", maxDescription+1), "exceeds"},
		"missing":   {http.StatusOK, "<root><device><serviceList></serviceList></device></root>", "not found"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			_, _, err := fetchService(server.URL+"/desc.xml", 2*time.Second)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("fetchService err = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestElementTextMissingReturnsEmpty(t *testing.T) {
	if got := elementText([]byte(`<root><a>1</a></root>`), "Missing"); got != "" {
		t.Fatalf("missing element = %q, want empty", got)
	}
}
