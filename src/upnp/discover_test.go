package upnp

import (
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDiscoveryReadsBufferedReplyAfterDeadline(t *testing.T) {
	conn, err := net.ListenUDP("udp4",
		&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	discovery := &discovery{
		conn:     conn,
		deadline: time.Now().Add(-time.Second),
		buffer:   make([]byte, 4096),
	}
	defer discovery.Close()

	sender, err := net.DialUDP("udp4", nil,
		conn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer sender.Close()

	response := "HTTP/1.1 200 OK\r\n" +
		"LOCATION: http://127.0.0.1:1234/description.xml\r\n\r\n"
	if _, err := sender.Write([]byte(response)); err != nil {
		t.Fatalf("write response: %v", err)
	}

	if _, err := discovery.next(); err != nil {
		t.Fatalf("buffered reply after deadline: %v", err)
	}
}

func TestDiscoveryNext(t *testing.T) {
	conn, err := net.ListenUDP("udp4",
		&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	discovery := &discovery{
		conn:     conn,
		deadline: time.Now().Add(time.Second),
		buffer:   make([]byte, 4096),
	}
	defer discovery.Close()

	sender, err := net.DialUDP("udp4", nil,
		conn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer sender.Close()

	response := "HTTP/1.1 200 OK\r\n" +
		"LOCATION: http://127.0.0.1:1234/description.xml\r\n\r\n"
	if _, err := sender.Write([]byte(response)); err != nil {
		t.Fatalf("write response: %v", err)
	}

	candidate, err := discovery.next()
	if err != nil {
		t.Fatalf("next: %v", err)
	}
	if candidate.location != "http://127.0.0.1:1234/description.xml" {
		t.Fatalf("location = %q", candidate.location)
	}
	if !candidate.gateway.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("gateway = %v", candidate.gateway)
	}
}

func TestDefaultRouteIPReturnsUsableAddressOrNil(t *testing.T) {
	ip := defaultRouteIP()
	if ip != nil && (ip.IsUnspecified() || ip.To4() == nil) {
		t.Fatalf("defaultRouteIP = %v, want usable IPv4 or nil (no route)", ip)
	}
}

func TestCreateSSDPSocketOnLoopback(t *testing.T) {
	conn, err := createSSDPSocket(net.IPv4(127, 0, 0, 1))
	if err != nil {
		t.Fatalf("createSSDPSocket: %v", err)
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || !local.IP.IsLoopback() {
		t.Fatalf("socket addr = %v, want loopback", conn.LocalAddr())
	}
}

func TestSendMSearchReachesLoopbackListener(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	sender, err := createSSDPSocket(net.IPv4(127, 0, 0, 1))
	if err != nil {
		t.Fatalf("create sender: %v", err)
	}
	defer sender.Close()
	dst := listener.LocalAddr().(*net.UDPAddr)
	if err := sendMSearch(sender, dst, time.Second); err != nil {
		t.Fatalf("sendMSearch: %v", err)
	}
	listener.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 4096)
	n, _, err := listener.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("read M-SEARCH: %v", err)
	}
	request := string(buf[:n])
	if !strings.Contains(request, "M-SEARCH * HTTP/1.1") || !strings.Contains(request, "ST: "+ssdpSearch) {
		t.Fatalf("request = %q, want M-SEARCH with SSDP search target", request)
	}
}

func TestNewDiscoveryWiresSocketAndReadsReply(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	d := newDiscovery(listener, time.Second)
	defer d.Close()
	if d.conn != listener || len(d.buffer) != ssdpBufferSize {
		t.Fatalf("newDiscovery = %+v, want listener + %d buffer", d, ssdpBufferSize)
	}
	if until := time.Until(d.deadline); until <= 0 || until > time.Second {
		t.Fatalf("deadline in %v, want within (0,1s]", until)
	}
	sender, err := net.DialUDP("udp4", nil, listener.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("dial sender: %v", err)
	}
	defer sender.Close()
	response := "HTTP/1.1 200 OK\r\nLOCATION: http://127.0.0.1:1234/desc.xml\r\n\r\n"
	if _, err := sender.Write([]byte(response)); err != nil {
		t.Fatalf("write response: %v", err)
	}
	candidate, err := d.next()
	if err != nil {
		t.Fatalf("next: %v", err)
	}
	if candidate.location != "http://127.0.0.1:1234/desc.xml" {
		t.Fatalf("location = %q", candidate.location)
	}
}

func TestStartDiscoveryOnLoopbackCapableHost(t *testing.T) {
	d, err := startDiscovery(200 * time.Millisecond)
	if err != nil {
		t.Skipf("startDiscovery unavailable in this environment (multicast): %v", err)
	}
	defer d.Close()
	if d.conn == nil {
		t.Fatal("startDiscovery returned discovery without socket")
	}
}

func TestFirstMappingViaLoopbackSSDP(t *testing.T) {
	gateway := &fakeGateway{}
	server := httptest.NewServer(gateway.handler())
	defer server.Close()

	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	d := &discovery{conn: listener, deadline: time.Now().Add(2 * time.Second), buffer: make([]byte, ssdpBufferSize)}
	defer d.Close()

	sender, err := net.DialUDP("udp4", nil, listener.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("dial sender: %v", err)
	}
	defer sender.Close()
	response := "HTTP/1.1 200 OK\r\nLOCATION: " + server.URL + "/desc.xml\r\n\r\n"
	if _, err := sender.Write([]byte(response)); err != nil {
		t.Fatalf("write SSDP response: %v", err)
	}
	mapping, err := firstMapping(d, 34568, 34568, 2*time.Second)
	if err != nil {
		t.Fatalf("firstMapping: %v", err)
	}
	if got := mapping.ExternalEndpoint().String(); got != "203.0.113.10:34568" {
		t.Fatalf("endpoint = %q, want 203.0.113.10:34568", got)
	}
}
