package server_test

import (
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/server"
	"github.com/Yarg-mirror/muh/src/store"
)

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
	payload, err := envelope.EncodeHello(server.ModeNode, name, peerCount, nil)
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

func (r *senderRecorder) Fail(string) (bool, error) { return true, nil }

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

func (r *recordingRecorder) Fail(string) (bool, error) { return true, nil }

func (r *recordingRecorder) Pending(_, _, _ string) ([]store.Message, error) {
	return nil, nil
}

func (r *recordingRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.msgs...)
}
