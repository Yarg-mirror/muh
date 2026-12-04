package main

import (
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestConnectBootstrap(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	connectBootstrap(srv, "127.0.0.1:9998 127.0.0.1:9999")

	peers := srv.PeerInfos()
	if len(peers) != 2 {
		t.Fatalf("expected 2 peers, got %d", len(peers))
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
