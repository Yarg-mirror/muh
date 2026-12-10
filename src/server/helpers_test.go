package server_test

import (
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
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

// forgedPeer is a raw UDP peer with its own identity, signing every
// envelope it sends to srv like a real node would.
type forgedPeer struct {
	conn    *net.UDPConn
	address string
	id      *identity.Identity
	srv     *server.Server
}

func (p *forgedPeer) write(t *testing.T, env *envelope.Envelope) {
	t.Helper()
	env.SenderID = p.id.ID()
	env.RecipientID = p.srv.ID()
	env.Flags |= envelope.FlagsSigned
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal forged envelope: %v", err)
	}
	data = append(data, p.id.Sign(data)...)
	dst, err := net.ResolveUDPAddr("udp", serverAddress(p.srv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}
	if _, err := p.conn.WriteToUDP(data, dst); err != nil {
		t.Fatalf("write forged envelope: %v", err)
	}
}

// handshakePeer connects srv to a fresh UDP peer and completes the HELLO.
func handshakePeer(t *testing.T, srv *server.Server, name string, peerCount int) string {
	t.Helper()
	return handshakePeerConn(t, srv, name, peerCount).address
}

func handshakePeerConn(t *testing.T, srv *server.Server, name string, peerCount int) *forgedPeer {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate forged identity: %v", err)
	}
	peer := &forgedPeer{conn: conn, address: conn.LocalAddr().String(), id: id, srv: srv}
	if err := srv.Connect(peer.address); err != nil {
		t.Fatalf("Connect(%s): %v", peer.address, err)
	}
	payload, err := envelope.EncodeHello(server.ModeNode, name, peerCount, id.PublicKey())
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	peer.write(t, &envelope.Envelope{Type: envelope.HELLO, Payload: payload})
	return peer
}

func forgedIdentity(t *testing.T) *identity.Identity {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate forged identity: %v", err)
	}
	return id
}

// signEnvelope signs env with id like a real node sending to recipientID.
func signEnvelope(t *testing.T, id *identity.Identity, env *envelope.Envelope, recipientID [16]byte) []byte {
	t.Helper()
	env.SenderID = id.ID()
	env.RecipientID = recipientID
	env.Flags |= envelope.FlagsSigned
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal signed envelope: %v", err)
	}
	return append(data, id.Sign(data)...)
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

func sendPeerList(t *testing.T, peer *forgedPeer, typ envelope.EnvelopeType, total int, addrs []*net.UDPAddr) {
	t.Helper()
	payload, err := envelope.EncodePeerList(total, addrs)
	if err != nil {
		t.Fatalf("encode peer list: %v", err)
	}
	peer.write(t, &envelope.Envelope{Type: typ, Payload: payload})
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
