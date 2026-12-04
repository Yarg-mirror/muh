package server

import (
	"fmt"
	"net"
	"testing"
	"time"
)

func waitPeerName(t *testing.T, srv *Server, name string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, p := range srv.PeerInfos() {
			if p.Name == name {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer %q not learned: %+v", name, srv.PeerInfos())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRejectTriggersHelloReconnect(t *testing.T) {
	alpha, err := New(0, nil, "alpha", ModeNode)
	if err != nil {
		t.Fatalf("New alpha failed: %v", err)
	}
	defer alpha.Close()

	bravo, err := New(0, nil, "bravo", ModeNode)
	if err != nil {
		t.Fatalf("New bravo failed: %v", err)
	}
	defer bravo.Close()

	go alpha.Serve()
	go bravo.Serve()

	port := bravo.Conn.LocalAddr().(*net.UDPAddr).Port
	addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("resolve bravo: %v", err)
	}

	// alpha knows bravo, but bravo does not know alpha.
	alpha.mu.Lock()
	alpha.peers[addr.String()] = &peer{addr: addr, lastActivity: time.Now()}
	alpha.mu.Unlock()

	if err := alpha.SendMsg(addr.String(), "reconnect"); err != nil {
		t.Fatalf("SendMsg failed: %v", err)
	}

	// bravo can only learn alpha if it receives the HELLO sent after REJECT.
	waitPeerName(t, bravo, "alpha")
	waitPeerName(t, alpha, "bravo")
}
