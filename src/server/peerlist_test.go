package server_test

import (
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/server"
)

func TestServerPeersSorted(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	for _, name := range []string{"p1", "p2", "p3"} {
		handshakePeer(t, srv, name, 0)
		waitPeerInfo(t, srv, name, server.ModeNode)
	}

	peers := srv.PeerInfos()
	if len(peers) != 3 {
		t.Fatalf("expected 3 peers, got %d", len(peers))
	}
	for i := 1; i < len(peers); i++ {
		_, prev, err := net.SplitHostPort(peers[i-1].Address)
		if err != nil {
			t.Fatalf("split %q: %v", peers[i-1].Address, err)
		}
		_, cur, err := net.SplitHostPort(peers[i].Address)
		if err != nil {
			t.Fatalf("split %q: %v", peers[i].Address, err)
		}
		prevPort, _ := strconv.Atoi(prev)
		curPort, _ := strconv.Atoi(cur)
		if prevPort > curPort {
			t.Fatalf("peers not sorted by port: %+v", peers)
		}
	}
}

func TestServerPeersExchange(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, address := handshakePeerConn(t, srv, "bob", 1)
	waitPeerInfo(t, srv, "bob", server.ModeNode)
	drainConn(conn)

	newPeer := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59998}
	sendPeerList(t, conn, srv, address, envelope.PEERS, 7,
		[]*net.UDPAddr{newPeer})

	buf := make([]byte, 2048)
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("read PEERS_ACK: %v", err)
	}
	var reply envelope.Envelope
	if err := reply.UnmarshalBinary(buf[:n]); err != nil {
		t.Fatalf("unmarshal reply: %v", err)
	}
	if err := reply.ValidateBinary(); err != nil {
		t.Fatalf("invalid reply checksum: %v", err)
	}
	if reply.Type != envelope.PEERS_ACK {
		t.Fatalf("reply type = %s, want PEERS_ACK", reply.Type.String())
	}
	total, addrs, err := envelope.DecodePeerList(reply.Payload)
	if err != nil {
		t.Fatalf("decode reply: %v", err)
	}
	if total != 1 {
		t.Fatalf("reply total = %d, want 1", total)
	}
	if len(addrs) != 0 {
		t.Fatalf("reply must not include the recipient or pending peers: %+v", addrs)
	}
	for _, info := range srv.PeerInfos() {
		if info.Address == newPeer.String() {
			t.Fatalf("pending gossip peer must stay hidden: %+v", info)
		}
	}
}

func TestServerPeersAckLearnsWithoutReply(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, address := handshakePeerConn(t, srv, "bob", 1)
	waitPeerInfo(t, srv, "bob", server.ModeNode)
	drainConn(conn)

	newPeer := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59996}
	sendPeerList(t, conn, srv, address, envelope.PEERS_ACK, 7,
		[]*net.UDPAddr{newPeer})

	buf := make([]byte, 2048)
	if err := conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	if _, _, err := conn.ReadFromUDP(buf); err == nil {
		t.Fatal("PEERS_ACK must not trigger a reply")
	}

	peers := srv.PeerInfos()
	if len(peers) != 1 || peers[0].Name != "bob" {
		t.Fatalf("pending gossip peer must stay hidden: %+v", peers)
	}
	if peers[0].PeerCount != 7 {
		t.Fatalf("peer count = %d, want 7", peers[0].PeerCount)
	}
}

func TestServerPongPeerListGuard(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, address := handshakePeerConn(t, srv, "bob", 5)
	handshakePeer(t, srv, "carol", 5)
	waitPeerInfo(t, srv, "bob", server.ModeNode)
	waitPeerInfo(t, srv, "carol", server.ModeNode)
	drainConn(conn)

	sendPong := func(count int) {
		t.Helper()
		payload, err := envelope.EncodePong(time.Now().UTC(), count)
		if err != nil {
			t.Fatalf("encode pong: %v", err)
		}
		env := &envelope.Envelope{Type: envelope.PONG, Payload: payload}
		env.SenderID = envelope.Fingerprint(address)
		raw, err := env.MarshalBinary()
		if err != nil {
			t.Fatalf("marshal pong: %v", err)
		}
		dst, err := net.ResolveUDPAddr("udp", serverAddress(srv))
		if err != nil {
			t.Fatalf("resolve server: %v", err)
		}
		if _, err := conn.WriteToUDP(raw, dst); err != nil {
			t.Fatalf("send pong: %v", err)
		}
	}

	expectNoPeers := func() {
		t.Helper()
		buf := make([]byte, 2048)
		if err := conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
			t.Fatalf("set deadline: %v", err)
		}
		if _, _, err := conn.ReadFromUDP(buf); err == nil {
			t.Fatal("PEERS must not be sent")
		}
	}

	// The server has two peers: 3 > 2 and 2 == 2 must stay silent.
	sendPong(3)
	expectNoPeers()
	sendPong(2)
	expectNoPeers()

	// 1 < 2: PEERS is expected.
	sendPong(1)
	buf := make([]byte, 2048)
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("read PEERS: %v", err)
	}
	var reply envelope.Envelope
	if err := reply.UnmarshalBinary(buf[:n]); err != nil {
		t.Fatalf("unmarshal PEERS: %v", err)
	}
	if err := reply.ValidateBinary(); err != nil {
		t.Fatalf("invalid PEERS checksum: %v", err)
	}
	if reply.Type != envelope.PEERS {
		t.Fatalf("reply type = %s, want PEERS", reply.Type.String())
	}
}

func TestServerPeersFullSenderSkipsAck(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, address := handshakePeerConn(t, srv, "bob", 200)
	waitPeerInfo(t, srv, "bob", server.ModeNode)
	drainConn(conn)

	newPeer := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59997}
	sendPeerList(t, conn, srv, address, envelope.PEERS, 200,
		[]*net.UDPAddr{newPeer})

	buf := make([]byte, 2048)
	if err := conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	if _, _, err := conn.ReadFromUDP(buf); err == nil {
		t.Fatal("full PEERS sender must not receive a PEERS_ACK")
	}
}
