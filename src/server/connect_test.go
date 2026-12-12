package server

import (
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

func TestConnectRejectsUnusableTargets(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	for _, target := range []string{
		"127.0.0.1:0",
		"0.0.0.0:34568",
		"[::]:34568",
		"224.0.0.1:34568",
		"255.255.255.255:34568",
	} {
		if err := srv.Connect(target); !errors.Is(err, ErrInvalidPeerAddress) {
			t.Fatalf("Connect(%q) = %v, want ErrInvalidPeerAddress", target, err)
		}
	}
	srv.mu.RLock()
	count := len(srv.peers)
	srv.mu.RUnlock()
	if count != 0 {
		t.Fatalf("invalid targets created %d peer entries", count)
	}
}

func TestSetAdvertise(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const endpoint = "203.0.113.10:34568"
	if err := srv.SetAdvertise(endpoint); err != nil {
		t.Fatalf("SetAdvertise failed: %v", err)
	}
	want := envelope.Fingerprint(endpoint)
	got := srv.endpointID(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59999})
	if got != want {
		t.Fatalf("endpoint fingerprint = %x, want %x", got, want)
	}

	for _, invalid := range []string{
		"not-a-peer",
		"127.0.0.1:0",
		"0.0.0.0:34568",
		"224.0.0.1:34568",
	} {
		if err := srv.SetAdvertise(invalid); !errors.Is(err, ErrInvalidPeerAddress) {
			t.Fatalf("SetAdvertise(%q) = %v, want ErrInvalidPeerAddress", invalid, err)
		}
	}
}

func TestConnectRejectsSelf(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	port := srv.Conn.LocalAddr().(*net.UDPAddr).Port
	target := fmt.Sprintf("127.0.0.1:%d", port)
	if err := srv.Connect(target); !errors.Is(err, ErrInvalidPeerAddress) {
		t.Fatalf("Connect(self) = %v, want ErrInvalidPeerAddress", err)
	}
	srv.mu.RLock()
	count := len(srv.peers)
	srv.mu.RUnlock()
	if count != 0 {
		t.Fatalf("self connection created %d peer entries", count)
	}
}

func TestConnectRejectsInvalidAddress(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	if err := srv.Connect("not-a-peer"); !errors.Is(err, ErrInvalidPeerAddress) {
		t.Fatalf("Connect(invalid) = %v, want ErrInvalidPeerAddress", err)
	}
	srv.mu.RLock()
	count := len(srv.peers)
	srv.mu.RUnlock()
	if count != 0 {
		t.Fatalf("invalid address created %d peer entries", count)
	}
}

func TestRejectFullDropsPendingPeer(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59997"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	srv.mu.RLock()
	addr := srv.peers[address].addr
	srv.mu.RUnlock()

	srv.handleReject(addr, envelope.RejectFull)
	srv.mu.RLock()
	_, still := srv.peers[address]
	srv.mu.RUnlock()
	if still {
		t.Fatal("pending peer survived a full REJECT")
	}
}

func TestConnectRejectsWhenFull(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	srv.mu.Lock()
	for i := 0; i < maxPeers; i++ {
		addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40000 + i}
		srv.peers[addr.String()] = &peer{addr: addr, connected: true}
	}
	srv.mu.Unlock()

	if err := srv.Connect("127.0.0.1:59999"); !errors.Is(err, ErrPeerLimitReached) {
		t.Fatalf("full peer list = %v, want ErrPeerLimitReached", err)
	}
}

func TestStartPingTwiceStartsOnce(t *testing.T) {
	srv, err := New(0, nil, "ping2", ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()
	srv.StartPing(time.Second)
	srv.StartPing(time.Second) // must be a no-op, Close waits for one loop
}
