package server

import (
	"net"
	"testing"
	"time"
)

func TestCheckPeersSendsThenRemoves(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59999"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	now := time.Now()
	interval := 100 * time.Millisecond
	srv.mu.Lock()
	p := srv.peers[address]
	p.lastActivity = now.Add(-250 * time.Millisecond)
	p.missed = 0
	srv.mu.Unlock()

	srv.checkPeers(now, interval)

	srv.mu.RLock()
	missed := p.missed
	srv.mu.RUnlock()
	if missed != 2 {
		t.Fatalf("missed = %d, want 2", missed)
	}

	srv.checkPeers(now, interval)
	srv.mu.RLock()
	missed = p.missed
	_, exists := srv.peers[address]
	srv.mu.RUnlock()
	if missed != 2 || !exists {
		t.Fatalf("peer pinged twice or removed too early: missed=%d exists=%v",
			missed, exists)
	}

	srv.checkPeers(now.Add(200*time.Millisecond), interval)
	srv.mu.RLock()
	_, exists = srv.peers[address]
	srv.mu.RUnlock()
	if exists {
		t.Fatalf("peer should be removed after missing more than %d intervals",
			maxMissedPing)
	}
}

func TestTouchPeerResetsLiveness(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59999"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	srv.mu.Lock()
	p := srv.peers[address]
	addr := p.addr
	p.lastActivity = time.Now().Add(-time.Hour)
	p.missed = 2
	srv.mu.Unlock()

	if !srv.touchPeer(addr) {
		t.Fatal("known peer must be found")
	}

	srv.mu.RLock()
	missed := p.missed
	active := time.Since(p.lastActivity) < time.Second
	srv.mu.RUnlock()
	if missed != 0 || !active {
		t.Fatalf("activity not reset: missed=%d active=%v", missed, active)
	}
	if srv.touchPeer(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}) {
		t.Fatal("unknown address must not be found")
	}
}
