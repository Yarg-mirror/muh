package main

import (
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/kane/uchat/src/server"
)

// newListener creates a TCP listener on an available port.
func newListener() (net.Listener, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return ln, nil
}

func TestConnectPeers(t *testing.T) {
	srv, err := server.New(0, nil, "test")
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	connectPeers(srv, "127.0.0.1:9998 127.0.0.1:9999")

	peers := srv.Peers()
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

func TestConnectPeersEmpty(t *testing.T) {
	srv, err := server.New(0, nil, "test")
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}
	defer srv.Close()

	connectPeers(srv, "")
	connectPeers(srv, "   ")

	peers := srv.Peers()
	if len(peers) != 0 {
		t.Fatalf("expected 0 peers for empty input, got %d", len(peers))
	}
}

func TestShutdownWebNoError(t *testing.T) {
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
