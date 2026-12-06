package server_test

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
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

func TestSendMsgRecordsLocalSender(t *testing.T) {
	rec := &senderRecorder{}
	srv, err := server.New(0, rec, "alice", server.ModeNode)
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	defer srv.Close()

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()

	addr := peer.LocalAddr().String()
	if err := srv.Connect(addr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := srv.SendMsg(addr, "hello"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got := rec.getSender(); got != "alice" {
		t.Fatalf("recorded sender = %q, want alice", got)
	}
}

func serverAddress(s *server.Server) string {
	return fmt.Sprintf("127.0.0.1:%d", s.Conn.LocalAddr().(*net.UDPAddr).Port)
}

func waitPeerInfo(t *testing.T, srv *server.Server, name, mode string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, peer := range srv.PeerInfos() {
			if peer.Name == name && peer.Mode == mode && peer.Address != "" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer %q/%q not learned: %+v", name, mode, srv.PeerInfos())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// handshakePeer connects srv to a fresh UDP peer and completes the HELLO.
func handshakePeer(t *testing.T, srv *server.Server, name string, peerCount int) string {
	t.Helper()
	_, address := handshakePeerConn(t, srv, name, peerCount)
	return address
}

func handshakePeerConn(t *testing.T, srv *server.Server, name string, peerCount int) (*net.UDPConn, string) {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	address := conn.LocalAddr().String()
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect(%s): %v", address, err)
	}
	payload, err := envelope.EncodeHello(server.ModeNode, name, peerCount)
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	env := &envelope.Envelope{Type: envelope.HELLO, Payload: payload}
	env.SenderID = envelope.Fingerprint(address)
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal hello: %v", err)
	}
	dst, err := net.ResolveUDPAddr("udp", serverAddress(srv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}
	if _, err := conn.WriteToUDP(raw, dst); err != nil {
		t.Fatalf("send hello: %v", err)
	}
	return conn, address
}

func drainConn(conn *net.UDPConn) {
	buf := make([]byte, 2048)
	for {
		if err := conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
			return
		}
		if _, _, err := conn.ReadFromUDP(buf); err != nil {
			break
		}
	}
	conn.SetReadDeadline(time.Time{})
}

func sendPeerList(t *testing.T, conn *net.UDPConn, srv *server.Server,
	address string, typ envelope.EnvelopeType, total int, addrs []*net.UDPAddr) {
	t.Helper()
	payload, err := envelope.EncodePeerList(total, addrs)
	if err != nil {
		t.Fatalf("encode peer list: %v", err)
	}
	env := &envelope.Envelope{Type: typ, Payload: payload}
	env.SenderID = envelope.Fingerprint(address)
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal peer list: %v", err)
	}
	dst, err := net.ResolveUDPAddr("udp", serverAddress(srv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}
	if _, err := conn.WriteToUDP(raw, dst); err != nil {
		t.Fatalf("send peer list: %v", err)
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

type senderRecorder struct {
	mu     sync.Mutex
	sender string
}

func (r *senderRecorder) Record(sender, _, _, _, _ string, _ []byte) (store.Message, bool, error) {
	r.mu.Lock()
	r.sender = sender
	r.mu.Unlock()
	return store.Message{Sender: sender}, true, nil
}

func (r *senderRecorder) Deliver(string) error { return nil }

func (r *senderRecorder) Pending(_, _, _ string) ([]store.Message, error) {
	return nil, nil
}

func (r *senderRecorder) getSender() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sender
}

// recordingRecorder captures recorded messages for assertions.
type recordingRecorder struct {
	mu   sync.Mutex
	msgs []string
}

func (r *recordingRecorder) Record(sender, recipient, message, checksum, sentAt string, _ []byte) (store.Message, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, message)
	return store.Message{
		Sender:    sender,
		Recipient: recipient,
		Message:   message,
		Checksum:  checksum,
		SentAt:    sentAt,
	}, true, nil
}

func (r *recordingRecorder) Deliver(checksum string) error {
	return nil
}

func (r *recordingRecorder) Pending(_, _, _ string) ([]store.Message, error) {
	return nil, nil
}
func (r *recordingRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.msgs...)
}

// TestServerRecordsControlLikeChat verifies chat bodies equal to control
// words are stored like any other message.
func TestServerRecordsControlLikeChat(t *testing.T) {
	rec := &recordingRecorder{}
	srv, err := server.New(0, rec, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer failed: %v", err)
	}
	defer peer.Close()

	addr := peer.LocalAddr().String()
	if err := srv.Connect(addr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	for _, msg := range []string{"ping", "pong"} {
		if err := srv.SendMsg(addr, msg); err != nil {
			t.Fatalf("SendMsg(%q) failed: %v", msg, err)
		}
	}

	msgs := rec.snapshot()
	if len(msgs) != 2 || msgs[0] != "ping" || msgs[1] != "pong" {
		t.Fatalf("control-like chat messages not recorded: %q", msgs)
	}
}

// TestServerDropsOversizedDatagram verifies a datagram larger than
// MaxMessageSize is dropped instead of being silently truncated.
func TestServerDropsOversizedDatagram(t *testing.T) {
	rec := &recordingRecorder{}
	srv, err := server.New(0, rec, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, address := handshakePeerConn(t, srv, "peer", 0)
	waitPeerInfo(t, srv, "peer", server.ModeNode)
	dst, err := net.ResolveUDPAddr("udp", serverAddress(srv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}

	// Oversized first: it must never be recorded.
	oversized := strings.Repeat("b", server.MaxMessageSize+1)
	if _, err := conn.WriteToUDP([]byte(oversized), dst); err != nil {
		t.Fatalf("write oversized failed: %v", err)
	}
	// A valid binary message must be recorded.
	small := strings.Repeat("a", 100)
	msg := &envelope.Envelope{Type: envelope.MSG, Payload: []byte(small)}
	msg.SenderID = envelope.Fingerprint(address)
	data, err := msg.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal small message: %v", err)
	}
	if _, err := conn.WriteToUDP(data, dst); err != nil {
		t.Fatalf("write small failed: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs := rec.snapshot()
		if len(msgs) > 0 {
			if len(msgs) != 1 || msgs[0] != small {
				t.Fatalf("expected only the small message, got %d messages",
					len(msgs))
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("small message was not recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestServerDropsNonBinaryDatagram verifies UDP datagrams that are not binary
// envelopes are ignored and never stored as chat.
func TestServerDropsNonBinaryDatagram(t *testing.T) {
	rec := &recordingRecorder{}
	srv, err := server.New(0, rec, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, err := net.Dial("udp", srv.Conn.LocalAddr().String())
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer conn.Close()

	if err := srv.Connect(conn.LocalAddr().String()); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	if _, err := conn.Write([]byte("not-an-envelope")); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	time.Sleep(100 * time.Millisecond)
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("non-binary datagram must not be stored: %q", got)
	}
}
