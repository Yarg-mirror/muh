package main

import (
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/server"
)

func TestRunRejectsHeadlessWithAPIMode(t *testing.T) {
	err := run(config{headless: true, apiOnly: true}, nil)
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("expected mode conflict error, got %v", err)
	}
}

// newListener creates a TCP listener on an available port.
func newListener() (net.Listener, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return ln, nil
}

func TestRunRejectsInvalidName(t *testing.T) {
	for _, name := range []string{
		strings.Repeat("a", server.MaxNameSize+1),
		string([]byte{0xff}),
	} {
		err := run(config{name: name}, nil)
		if err == nil || !strings.Contains(err.Error(), "name") {
			t.Fatalf("run with invalid name %q: got %v, want name error", name, err)
		}
	}
}

func TestSetupEndpointRejectsInvalidAdvertise(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	mapping, err := setupEndpoint(srv,
		config{advertise: "not-an-address", upnpEnabled: false})
	if err == nil || !strings.Contains(err.Error(), "advertise") {
		t.Fatalf("setupEndpoint = %v, %v; want advertise error", mapping, err)
	}
}

func TestConnectBootstrap(t *testing.T) {
	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen bootstrap peer: %v", err)
	}
	defer peer.Close()

	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	connectBootstrap(srv, peer.LocalAddr().String())

	buf := make([]byte, 2048)
	if err := peer.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	n, _, err := peer.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("bootstrap peer received no HELLO: %v", err)
	}
	var env envelope.Envelope
	if err := env.UnmarshalBinary(buf[:n]); err != nil {
		t.Fatalf("bootstrap datagram is not a binary envelope: %v", err)
	}
	if env.Type != envelope.HELLO {
		t.Fatalf("bootstrap datagram type = %s, want HELLO", env.Type.String())
	}
	mode, name, peerCount, err := envelope.DecodeHello(env.Payload)
	if err != nil {
		t.Fatalf("decode HELLO payload: %v", err)
	}
	if mode != "node" || name != "test" || peerCount != 1 {
		t.Fatalf("HELLO payload = (%q, %q, %d), want (node, test, 1)",
			mode, name, peerCount)
	}
	if peers := srv.PeerInfos(); len(peers) != 0 {
		t.Fatalf("pending bootstrap peers must not be listed: %+v", peers)
	}
}

func TestShutdownWeb(t *testing.T) {
	ln, err := newListener()
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()

	srv := &http.Server{}
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ln)
	}()

	shutdownWeb(srv)

	select {
	case err := <-done:
		if err != http.ErrServerClosed && err != nil {
			t.Fatalf("unexpected Serve error after shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after shutdown")
	}
}

func TestConnectBootstrapEmpty(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	connectBootstrap(srv, "")
	connectBootstrap(srv, "   ")

	peers := srv.PeerInfos()
	if len(peers) != 0 {
		t.Fatalf("expected 0 peers for empty input, got %d", len(peers))
	}
}
