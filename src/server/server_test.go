package server_test

import (
	"testing"

	"github.com/kane/uchat/src/server"
)

func TestServerNew(t *testing.T) {
	// Port 0 selects an available port automatically
	srv, err := server.New(0, nil)
	if err != nil {
		t.Fatalf("New(0) failed: %v", err)
	}
	defer srv.Close()
	// Verify server was created successfully
	if srv == nil {
		t.Fatal("expected non-nil server")
	}
}

func TestServerConnectAndPeers(t *testing.T) {
	srv, err := server.New(0, nil)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	// Initially no peers
	peers := srv.Peers()
	if len(peers) != 0 {
		t.Fatalf("expected 0 peers initially, got %d", len(peers))
	}

	// Connect a peer
	if err := srv.Connect("127.0.0.1:9999"); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	peers = srv.Peers()
	if len(peers) != 1 {
		t.Fatalf("expected 1 peer after connect, got %d", len(peers))
	}
	if peers[0] != "127.0.0.1:9999" {
		t.Fatalf("unexpected peer address: %s", peers[0])
	}
}

func TestServerPeersSorted(t *testing.T) {
	srv, err := server.New(0, nil)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	// Add multiple peers in non-sorted order
	srv.Connect("127.0.0.1:9998")
	srv.Connect("127.0.0.1:9999")
	srv.Connect("127.0.0.1:9997")

	peers := srv.Peers()
	if len(peers) != 3 {
		t.Fatalf("expected 3 peers, got %d", len(peers))
	}
	// Peers should be sorted by port number
	if peers[0] != "127.0.0.1:9997" {
		t.Fatalf("first peer should be 9997, got %s", peers[0])
	}
	if peers[1] != "127.0.0.1:9998" {
		t.Fatalf("second peer should be 9998, got %s", peers[1])
	}
	if peers[2] != "127.0.0.1:9999" {
		t.Fatalf("third peer should be 9999, got %s", peers[2])
	}
}
