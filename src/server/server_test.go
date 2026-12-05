package server_test

import (
	"fmt"
	"net"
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

	// Initially no peers
	peers := srv.PeerInfos()
	if len(peers) != 0 {
		t.Fatalf("expected 0 peers initially, got %d", len(peers))
	}

	// Connect a peer
	if err := srv.Connect("127.0.0.1:9999"); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	peers = srv.PeerInfos()
	if len(peers) != 1 {
		t.Fatalf("expected 1 peer after connect, got %d", len(peers))
	}
	if peers[0].Address != "127.0.0.1:9999" {
		t.Fatalf("unexpected peer address: %s", peers[0].Address)
	}
	if peers[0].Status != server.PeerStatusOnline {
		t.Fatalf("unexpected peer status: %s", peers[0].Status)
	}
}

func TestServerPeersSorted(t *testing.T) {
	srv, err := server.New(0, nil, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	// Add multiple peers in non-sorted order
	srv.Connect("127.0.0.1:9998")
	srv.Connect("127.0.0.1:9999")
	srv.Connect("127.0.0.1:9997")

	peers := srv.PeerInfos()
	if len(peers) != 3 {
		t.Fatalf("expected 3 peers, got %d", len(peers))
	}
	// Peers should be sorted by port number
	if peers[0].Address != "127.0.0.1:9997" {
		t.Fatalf("first peer should be 9997, got %s", peers[0].Address)
	}
	if peers[1].Address != "127.0.0.1:9998" {
		t.Fatalf("second peer should be 9998, got %s", peers[1].Address)
	}
	if peers[2].Address != "127.0.0.1:9999" {
		t.Fatalf("third peer should be 9999, got %s", peers[2].Address)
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
		for _, p := range srv.PeerInfos() {
			if p.Name == name && p.Mode == mode && p.Address != "" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer %q/%q not learned: %+v", name, mode, srv.PeerInfos())
		}
		time.Sleep(10 * time.Millisecond)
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

	conn, err := net.Dial("udp", srv.Conn.LocalAddr().String())
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer conn.Close()

	if err := srv.Connect(conn.LocalAddr().String()); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	// Oversized first: it must never be recorded.
	oversized := strings.Repeat("b", server.MaxMessageSize+1)
	if _, err := conn.Write([]byte(oversized)); err != nil {
		t.Fatalf("write oversized failed: %v", err)
	}
	// A valid binary message must be recorded.
	small := strings.Repeat("a", 100)
	msg := &envelope.Envelope{Type: envelope.MSG, Payload: []byte(small)}
	msg.SenderID = envelope.Fingerprint(conn.LocalAddr().String())
	data, err := msg.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal small message: %v", err)
	}
	if _, err := conn.Write(data); err != nil {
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
