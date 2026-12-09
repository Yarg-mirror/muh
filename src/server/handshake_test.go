package server_test

import (
	"net"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/server"
)

func TestServerNew(t *testing.T) {
	// Port 0 selects an available port automatically
	srv, err := server.New(0, nil, "test", server.ModeNode)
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
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	// Initially no peers
	if peers := srv.PeerInfos(); len(peers) != 0 {
		t.Fatalf("expected 0 peers initially, got %d", len(peers))
	}

	address := handshakePeer(t, srv, "bob", 5)
	waitPeerInfo(t, srv, "bob", server.ModeNode)

	peers := srv.PeerInfos()
	if len(peers) != 1 {
		t.Fatalf("expected 1 peer after handshake, got %d", len(peers))
	}
	if peers[0].Address != address {
		t.Fatalf("unexpected peer address: %s", peers[0].Address)
	}
	if peers[0].PeerCount != 5 {
		t.Fatalf("peer count = %d, want 5", peers[0].PeerCount)
	}
}

func TestServerClampsHelloPeerCount(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	handshakePeer(t, srv, "bob", 65535)
	waitPeerInfo(t, srv, "bob", server.ModeNode)
	peers := srv.PeerInfos()
	if len(peers) != 1 || peers[0].PeerCount != 200 {
		t.Fatalf("peer count not clamped: %+v", peers)
	}
}

func TestServerIgnoresRejectFromUnknownPeer(t *testing.T) {
	srv, err := server.New(0, nil, "alice", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	client, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen client: %v", err)
	}
	defer client.Close()

	payload, err := envelope.EncodeReject(envelope.RejectUnknownPeer)
	if err != nil {
		t.Fatalf("encode reject: %v", err)
	}
	reject := envelope.New(envelope.REJECT)
	reject.Payload = payload
	reject.SenderID = envelope.Fingerprint(client.LocalAddr().String())
	data, err := reject.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal reject: %v", err)
	}

	addr, err := net.ResolveUDPAddr("udp", serverAddress(srv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}
	if _, err := client.WriteToUDP(data, addr); err != nil {
		t.Fatalf("send reject: %v", err)
	}

	if err := client.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	buf := make([]byte, 65535)
	if _, _, err := client.ReadFromUDP(buf); err == nil {
		t.Fatal("unknown peer's REJECT was answered with another REJECT")
	}
	if peers := srv.PeerInfos(); len(peers) != 0 {
		t.Fatalf("unknown REJECT created a peer: %+v", peers)
	}
}

func TestServerHelloHandshake(t *testing.T) {
	alice, err := server.New(0, nil, "alice", server.ModeNode)
	if err != nil {
		t.Fatalf("create alice: %v", err)
	}
	defer alice.Close()

	bob, err := server.New(0, nil, "bob", server.ModeHeadless)
	if err != nil {
		t.Fatalf("create bob: %v", err)
	}
	defer bob.Close()

	go alice.Serve()
	go bob.Serve()

	if err := alice.Connect(serverAddress(bob)); err != nil {
		t.Fatalf("alice connect: %v", err)
	}

	waitPeerInfo(t, alice, "bob", server.ModeHeadless)
	waitPeerInfo(t, bob, "alice", server.ModeNode)
}

func TestServerRejectsUnknownEnvelope(t *testing.T) {
	srv, err := server.New(0, nil, "alice", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	client, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen client: %v", err)
	}
	defer client.Close()

	ping := envelope.New(envelope.PING)
	ping.SenderID = envelope.Fingerprint(client.LocalAddr().String())
	data, err := ping.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal ping: %v", err)
	}

	addr, err := net.ResolveUDPAddr("udp", serverAddress(srv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}
	if _, err := client.WriteToUDP(data, addr); err != nil {
		t.Fatalf("send ping: %v", err)
	}

	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	buf := make([]byte, 65535)
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("read reject: %v", err)
	}
	var rejection envelope.Envelope
	if err := rejection.UnmarshalBinary(buf[:n]); err != nil {
		t.Fatalf("unmarshal binary reject: %v", err)
	}
	if err := rejection.ValidateBinary(); err != nil {
		t.Fatalf("invalid binary REJECT checksum: %v", err)
	}
	if rejection.Type != envelope.REJECT {
		t.Fatalf("response type = %s, want REJECT", rejection.Type.String())
	}
	if peers := srv.PeerInfos(); len(peers) != 0 {
		t.Fatalf("unknown peer must not be added: %+v", peers)
	}
}
