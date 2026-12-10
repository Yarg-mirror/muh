package server

import (
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/store"
)

func waitPeerName(t *testing.T, srv *Server, name string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, peer := range srv.PeerInfos() {
			if peer.Name == name {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer %q not learned: %+v", name, srv.PeerInfos())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitStoredMessage(t *testing.T, messageStore *store.Store, text string) store.Message {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs, err := messageStore.Messages(0, 0)
		if err != nil {
			t.Fatalf("Messages failed: %v", err)
		}
		for _, msg := range msgs {
			if msg.Message == text {
				return msg
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("message %q not stored", text)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitDelivered(t *testing.T, messageStore *store.Store, checksum string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs, err := messageStore.Messages(0, 0)
		if err != nil {
			t.Fatalf("Messages failed: %v", err)
		}
		for _, msg := range msgs {
			if msg.Checksum == checksum && msg.Delivered {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("message %q not delivered", checksum)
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
	seeded := &peer{addr: addr, connected: true, lastActivity: time.Now()}
	copy(seeded.pubKey[:], bravo.identity.PublicKey())
	seeded.hasPubKey = true
	alpha.mu.Lock()
	alpha.peers[addr.String()] = seeded
	alpha.mu.Unlock()

	if err := alpha.SendMsg(addr.String(), "reconnect"); err != nil {
		t.Fatalf("SendMsg failed: %v", err)
	}

	// bravo can only learn alpha if it receives the HELLO sent after REJECT.
	waitPeerName(t, bravo, "alpha")
	waitPeerName(t, alpha, "bravo")
}

func TestReconnectResendsPendingMessage(t *testing.T) {
	alphaStore, err := store.Open(filepath.Join(t.TempDir(), "alpha.db"))
	if err != nil {
		t.Fatalf("open alpha store: %v", err)
	}
	defer alphaStore.Close()
	bravoStore, err := store.Open(filepath.Join(t.TempDir(), "bravo.db"))
	if err != nil {
		t.Fatalf("open bravo store: %v", err)
	}
	defer bravoStore.Close()

	alpha, err := New(0, alphaStore, "alpha", ModeNode)
	if err != nil {
		t.Fatalf("New alpha failed: %v", err)
	}
	defer alpha.Close()
	bravo, err := New(0, bravoStore, "bravo", ModeNode)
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

	seeded := &peer{addr: addr, connected: true, lastActivity: time.Now()}
	copy(seeded.pubKey[:], bravo.identity.PublicKey())
	seeded.hasPubKey = true
	alpha.mu.Lock()
	alpha.peers[addr.String()] = seeded
	alpha.mu.Unlock()

	const text = "resend me"
	if err := alpha.SendMsg(addr.String(), text); err != nil {
		t.Fatalf("SendMsg failed: %v", err)
	}

	stored := waitStoredMessage(t, bravoStore, text)
	if stored.SentAt == "" || len(stored.RawEnvelope) == 0 {
		t.Fatalf("stored message lacks timestamp or raw envelope: %+v", stored)
	}
	waitDelivered(t, alphaStore, stored.Checksum)
}

// TestRejectImmediatelyAfterConnectReconnects verifies that a lost initial
// HELLO does not put the new peer in reconnect cooldown. A message rejected
// before any HELLO exchange must trigger HELLO and resend immediately.
func TestRejectImmediatelyAfterConnectReconnects(t *testing.T) {
	alphaStore, err := store.Open(filepath.Join(t.TempDir(), "alpha.db"))
	if err != nil {
		t.Fatalf("open alpha store: %v", err)
	}
	defer alphaStore.Close()
	bravoStore, err := store.Open(filepath.Join(t.TempDir(), "bravo.db"))
	if err != nil {
		t.Fatalf("open bravo store: %v", err)
	}
	defer bravoStore.Close()

	alpha, err := New(0, alphaStore, "alpha", ModeNode)
	if err != nil {
		t.Fatalf("New alpha failed: %v", err)
	}
	defer alpha.Close()
	bravo, err := New(0, bravoStore, "bravo", ModeNode)
	if err != nil {
		t.Fatalf("New bravo failed: %v", err)
	}
	defer bravo.Close()

	port := bravo.Conn.LocalAddr().(*net.UDPAddr).Port
	addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("resolve bravo: %v", err)
	}

	// Simulate a lost initial HELLO: bravo is bound but not serving yet.
	if err := alpha.Connect(addr.String()); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	bravo.Conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	drain := make([]byte, MaxMessageSize)
	for {
		if _, _, err := bravo.Conn.ReadFromUDP(drain); err != nil {
			break
		}
	}
	bravo.Conn.SetReadDeadline(time.Time{})

	go alpha.Serve()
	go bravo.Serve()
	alpha.mu.Lock()
	if seeded := alpha.peers[addr.String()]; seeded != nil {
		copy(seeded.pubKey[:], bravo.identity.PublicKey())
		seeded.hasPubKey = true
	}
	alpha.mu.Unlock()

	const text = "immediate reconnect"
	if err := alpha.SendMsg(addr.String(), text); err != nil {
		t.Fatalf("SendMsg failed: %v", err)
	}

	waitPeerName(t, bravo, "alpha")
	stored := waitStoredMessage(t, bravoStore, text)
	waitDelivered(t, alphaStore, stored.Checksum)
}
