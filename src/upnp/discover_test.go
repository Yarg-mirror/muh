package upnp

import (
	"net"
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
