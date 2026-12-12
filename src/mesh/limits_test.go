package mesh

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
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
	srv, err := New(0, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59999}
	srv.learnPeer(addr, strings.Repeat("x", MaxNameSize+1), ModeNode, 0, nil)
	if peers := srv.PeerInfos(); len(peers) != 0 {
		t.Fatalf("invalid name must not be learned: %+v", peers)
	}

	srv.learnPeer(addr, strings.Repeat("x", MaxNameSize), ModeNode, 0, nil)
	peers := srv.PeerInfos()
	if len(peers) != 1 || peers[0].Name != strings.Repeat("x", MaxNameSize) {
		t.Fatalf("valid name not learned: %+v", peers)
	}
}

func TestServerRejectsHelloWhenFull(t *testing.T) {
	srv, err := New(0, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	srv.mu.Lock()
	for i := 0; i < maxPeers; i++ {
		addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40000 + i}
		srv.peers[endpointKey(addr)] = &peer{addr: addr, connected: true}
	}
	srv.mu.Unlock()

	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer conn.Close()

	bobID, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate bob identity: %v", err)
	}
	payload, err := envelope.EncodeHelloObserved(ModeNode, "bob", 0, bobID.PublicKey(), "")
	if err != nil {
		t.Fatalf("encode HELLO: %v", err)
	}
	env := envelope.New(envelope.HELLO)
	env.Payload = payload
	env.SenderID = bobID.ID()
	env.RecipientID = serverID(srv)
	env.Flags |= envelope.FlagsSigned
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal HELLO: %v", err)
	}
	data = append(data, bobID.Sign(data)...)
	dst := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: srv.Conn.LocalAddr().(*net.UDPAddr).Port}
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
	_, known := srv.peers[endpointKey(conn.LocalAddr().(*net.UDPAddr))]
	srv.mu.RUnlock()
	if count != maxPeers || known {
		t.Fatalf("peer list changed: count=%d known=%v", count, known)
	}
}
