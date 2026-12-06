package server

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/store"
)

func messageEnvelopeLen(text string) int {
	env := &envelope.Envelope{
		Type:    envelope.MSG,
		Payload: []byte(text),
	}
	data, err := env.MarshalBinary()
	if err != nil {
		panic(err)
	}
	return len(data)
}

func TestMaxMessageEnvelopeBoundaries(t *testing.T) {
	if got := messageEnvelopeLen("a"); got != envelope.BinaryHeaderSize+1 {
		t.Fatalf("minimum envelope = %d, want %d",
			got, envelope.BinaryHeaderSize+1)
	}
	if got := messageEnvelopeLen(strings.Repeat("a", envelope.BinaryMaxPayload)); got != MaxMessageSize {
		t.Fatalf("payload limit envelope = %d, want %d", got, MaxMessageSize)
	}
	tooBig := &envelope.Envelope{
		Type:    envelope.MSG,
		Payload: []byte(strings.Repeat("a", envelope.BinaryMaxPayload+1)),
	}
	if _, err := tooBig.MarshalBinary(); err == nil {
		t.Fatal("one byte above the payload limit must not encode")
	}

	// The limit counts UTF-8 bytes, not characters.
	twoByte := strings.Repeat("é", envelope.BinaryMaxPayload/2)
	if got := messageEnvelopeLen(twoByte); got != MaxMessageSize {
		t.Fatalf("two-byte payload limit envelope = %d, want %d",
			got, MaxMessageSize)
	}
}

func TestValidateName(t *testing.T) {
	valid := []string{
		strings.Repeat("a", MaxNameSize),
		strings.Repeat("é", 8), // 16 UTF-8 bytes
	}
	for _, name := range valid {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) = %v, want nil", name, err)
		}
	}

	invalid := []string{
		"",
		strings.Repeat("a", MaxNameSize+1),
		strings.Repeat("é", 9), // 18 UTF-8 bytes
		string([]byte{0xff}),
	}
	for _, name := range invalid {
		if err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) = nil, want error", name)
		}
	}
}

func TestLearnPeerRejectsInvalidName(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59999}
	srv.learnPeer(addr, strings.Repeat("x", MaxNameSize+1), ModeNode, 0)
	if peers := srv.PeerInfos(); len(peers) != 0 {
		t.Fatalf("invalid name must not be learned: %+v", peers)
	}

	srv.learnPeer(addr, strings.Repeat("x", MaxNameSize), ModeNode, 0)
	peers := srv.PeerInfos()
	if len(peers) != 1 || peers[0].Name != strings.Repeat("x", MaxNameSize) {
		t.Fatalf("valid name not learned: %+v", peers)
	}
}

type limitRecorder struct {
	msgs []string
}

func (r *limitRecorder) Record(sender, recipient, message, checksum, sentAt string, _ []byte) (store.Message, bool, error) {
	r.msgs = append(r.msgs, message)
	return store.Message{
		Sender:    sender,
		Recipient: recipient,
		Message:   message,
		Checksum:  checksum,
		SentAt:    sentAt,
	}, true, nil
}

func (r *limitRecorder) Deliver(string) error { return nil }

func (r *limitRecorder) Pending(_, _, _ string) ([]store.Message, error) {
	return nil, nil
}

func (r *limitRecorder) snapshot() []string {
	return append([]string(nil), r.msgs...)
}

func TestServerRejectsHelloWhenFull(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	srv.mu.Lock()
	for i := 0; i < maxPeers; i++ {
		addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40000 + i}
		srv.peers[addr.String()] = &peer{addr: addr, connected: true}
	}
	srv.mu.Unlock()

	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer conn.Close()

	payload, err := envelope.EncodeHello(ModeNode, "bob", 0)
	if err != nil {
		t.Fatalf("encode HELLO: %v", err)
	}
	env := envelope.New(envelope.HELLO)
	env.Payload = payload
	env.SenderID = envelope.Fingerprint(conn.LocalAddr().String())
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal HELLO: %v", err)
	}
	dst := &net.UDPAddr{
		IP:   net.IPv4(127, 0, 0, 1),
		Port: srv.Conn.LocalAddr().(*net.UDPAddr).Port,
	}
	if _, err := conn.WriteToUDP(data, dst); err != nil {
		t.Fatalf("write HELLO: %v", err)
	}

	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	buf := make([]byte, MaxMessageSize)
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("read REJECT: %v", err)
	}
	reply := &envelope.Envelope{}
	if err := reply.UnmarshalBinary(buf[:n]); err != nil {
		t.Fatalf("decode reply: %v", err)
	}
	if err := reply.ValidateBinary(); err != nil {
		t.Fatalf("validate reply: %v", err)
	}
	if reply.Type != envelope.REJECT {
		t.Fatalf("reply type = %v, want REJECT", reply.Type)
	}
	reason, err := envelope.DecodeReject(reply.Payload)
	if err != nil || reason != envelope.RejectFull {
		t.Fatalf("reject reason = %d, %v, want full", reason, err)
	}

	srv.mu.RLock()
	count := len(srv.peers)
	_, known := srv.peers[conn.LocalAddr().String()]
	srv.mu.RUnlock()
	if count != maxPeers || known {
		t.Fatalf("peer list changed: count=%d known=%v", count, known)
	}
}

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

func TestDiscoverEndpoint(t *testing.T) {
	observer, err := New(0, nil, "observer", ModeNode)
	if err != nil {
		t.Fatalf("New observer failed: %v", err)
	}
	defer observer.Close()
	go observer.Serve()

	client, err := New(0, nil, "client", ModeNode)
	if err != nil {
		t.Fatalf("New client failed: %v", err)
	}
	defer client.Close()

	observerPort := observer.Conn.LocalAddr().(*net.UDPAddr).Port
	observerAddress := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: observerPort}
	if err := client.DiscoverEndpoint(observerAddress.String()); err != nil {
		t.Fatalf("DiscoverEndpoint failed: %v", err)
	}
	srvPort := client.Conn.LocalAddr().(*net.UDPAddr).Port
	if client.advertised == nil || client.advertised.Port != srvPort ||
		!client.advertised.IP.IsLoopback() {
		t.Fatalf("discovered endpoint = %v, want loopback:%d",
			client.advertised, srvPort)
	}
}

func TestDiscoverEndpointRejectsInvalidObserver(t *testing.T) {
	srv, err := New(0, nil, "client", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	if err := srv.DiscoverEndpoint("not-a-peer"); !errors.Is(err, ErrInvalidPeerAddress) {
		t.Fatalf("DiscoverEndpoint = %v, want ErrInvalidPeerAddress", err)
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

	srv.handleReject(addr, envelope.RejectReasonName(envelope.RejectFull))
	srv.mu.RLock()
	_, still := srv.peers[address]
	srv.mu.RUnlock()
	if still {
		t.Fatal("pending peer survived a full REJECT")
	}
}

func TestSendMsgErrors(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	if err := srv.SendMsg("not-a-peer", "hello"); !errors.Is(err, ErrInvalidPeerAddress) {
		t.Fatalf("invalid address = %v, want ErrInvalidPeerAddress", err)
	}
	if err := srv.SendMsg("127.0.0.1:59999", "hello"); !errors.Is(err, ErrPeerNotFound) {
		t.Fatalf("unknown peer = %v, want ErrPeerNotFound", err)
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

func TestSendMsgRejectsEnvelopeTooLarge(t *testing.T) {
	rec := &limitRecorder{}
	srv, err := New(0, rec, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59999"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	if err := srv.SendMsg(address, strings.Repeat("<", 1200)); err == nil {
		t.Fatal("oversized serialized envelope must be rejected")
	}
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("oversized message must not be recorded: %q", got)
	}

	if err := srv.SendMsg(address, strings.Repeat("a", 1000)); err != nil {
		t.Fatalf("1000 ASCII bytes should fit: %v", err)
	}
	if got := rec.snapshot(); len(got) != 1 || got[0] != strings.Repeat("a", 1000) {
		t.Fatalf("valid message not recorded: %d bytes", len(got))
	}
}
