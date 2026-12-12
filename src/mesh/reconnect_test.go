package mesh

import (
	"crypto/ed25519"
	"net"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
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

// seedKnownPeer registers addr as a connected peer with the given key,
// as if a previous handshake had already pinned it.
func seedKnownPeer(t *testing.T, srv *Server, addr *net.UDPAddr, publicKey ed25519.PublicKey) {
	t.Helper()
	seeded := &peer{addr: addr, connected: true, lastActivity: time.Now()}
	copy(seeded.pubKey[:], publicKey)
	seeded.hasPubKey = true
	srv.mu.Lock()
	srv.peers[addr.String()] = seeded
	srv.connectedCount++
	srv.mu.Unlock()
}

// TestRejectTriggersHelloReconnect verifies that a node which knows a
// peer but was forgotten by it re-announces itself on REJECT.
func TestRejectTriggersHelloReconnect(t *testing.T) {
	alpha, err := New(0, "alpha", ModeNode)
	if err != nil {
		t.Fatalf("New alpha failed: %v", err)
	}
	defer alpha.Close()
	bravo, err := New(0, "bravo", ModeNode)
	if err != nil {
		t.Fatalf("New bravo failed: %v", err)
	}
	defer bravo.Close()

	go alpha.Serve()
	go bravo.Serve()

	port := bravo.Conn.LocalAddr().(*net.UDPAddr).Port
	bravoAddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
	seedKnownPeer(t, alpha, bravoAddr, bravo.identity.PublicKey())

	// A signed envelope other than HELLO from a peer bravo does not know
	// must draw REJECT, which makes alpha re-announce itself.
	probe := envelope.New(envelope.PING)
	data, err := alpha.encodeEnvelope(bravoAddr, probe)
	if err != nil {
		t.Fatalf("encode PING: %v", err)
	}
	if _, err := alpha.Conn.WriteToUDP(data, bravoAddr); err != nil {
		t.Fatalf("write PING: %v", err)
	}

	waitPeerName(t, bravo, "alpha")
	waitPeerName(t, alpha, "bravo")
}

// TestRejectUnknownSenderSendsNoHello verifies that a storeless node's
// REJECT (code 2) does not make the sender re-announce itself: its
// messages to that peer are refused, a HELLO would only loop.
func TestRejectUnknownSenderSendsNoHello(t *testing.T) {
	alpha, err := New(0, "alpha", ModeNode)
	if err != nil {
		t.Fatalf("New alpha failed: %v", err)
	}
	defer alpha.Close()

	listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	bravoAddr := listener.LocalAddr().(*net.UDPAddr)
	seedKnownPeer(t, alpha, bravoAddr, alpha.identity.PublicKey())

	alpha.handleReject(bravoAddr, envelope.RejectUnknownSender)

	deadline := time.Now().Add(300 * time.Millisecond)
	if err := listener.SetReadDeadline(deadline); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	buffer := make([]byte, 2048)
	if _, _, err := listener.ReadFromUDP(buffer); err == nil {
		t.Fatalf("alpha sent a datagram after REJECT unknown_sender, want none")
	}
}
