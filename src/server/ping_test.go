package server

import (
	"net"
	"testing"
	"time"
)

func TestCheckPeersPingsThenMarksOffline(t *testing.T) {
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
	if got := srv.PeerInfos()[0].Status; got != PeerStatusAbsent {
		t.Fatalf("status = %q, want %q", got, PeerStatusAbsent)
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
	missed = p.missed
	_, exists = srv.peers[address]
	srv.mu.RUnlock()
	if !exists {
		t.Fatal("offline peer must stay listed")
	}
	if missed != maxMissedPing+1 {
		t.Fatalf("missed = %d, want %d", missed, maxMissedPing+1)
	}
	if got := srv.PeerInfos()[0].Status; got != PeerStatusOffline {
		t.Fatalf("status = %q, want %q", got, PeerStatusOffline)
	}
}

func TestPeerStatus(t *testing.T) {
	tests := []struct {
		missed int
		want   string
	}{
		{0, PeerStatusOnline},
		{1, PeerStatusAbsent},
		{maxMissedPing, PeerStatusAbsent},
		{maxMissedPing + 1, PeerStatusOffline},
	}
	for _, tt := range tests {
		if got := peerStatus(tt.missed); got != tt.want {
			t.Errorf("peerStatus(%d) = %q, want %q", tt.missed, got, tt.want)
		}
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
	if got := srv.PeerInfos()[0].Status; got != PeerStatusOnline {
		t.Fatalf("status = %q, want %q", got, PeerStatusOnline)
	}
	if srv.touchPeer(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}) {
		t.Fatal("unknown address must not be found")
	}
}
