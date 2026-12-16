package messaging

import (
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func mustUDPAddr(t *testing.T, text string) *net.UDPAddr {
	t.Helper()
	addr, err := net.ResolveUDPAddr("udp", text)
	if err != nil {
		t.Fatalf("resolve %s: %v", text, err)
	}
	return addr
}

// fakeConn is a scripted UDP socket: captured writes, injectable error.
type fakeConn struct {
	mu       sync.Mutex
	writes   [][]byte
	writeErr error
	local    *net.UDPAddr
}

func newFakeConn() *fakeConn {
	return &fakeConn{local: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 34568}}
}

func (f *fakeConn) ReadFromUDP([]byte) (int, *net.UDPAddr, error) {
	return 0, nil, net.ErrClosed
}

func (f *fakeConn) WriteToUDP(data []byte, _ *net.UDPAddr) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	f.writes = append(f.writes, append([]byte(nil), data...))
	return len(data), nil
}

func (f *fakeConn) SetReadDeadline(time.Time) error { return nil }
func (f *fakeConn) Close() error                    { return nil }
func (f *fakeConn) LocalAddr() net.Addr             { return f.local }

func (f *fakeConn) writtenEnvelopes(t *testing.T) []*envelope.Envelope {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	envs := make([]*envelope.Envelope, 0, len(f.writes))
	for _, raw := range f.writes {
		env := &envelope.Envelope{}
		if err := env.UnmarshalBinary(raw); err != nil {
			t.Fatalf("decode captured write: %v", err)
		}
		envs = append(envs, env)
	}
	return envs
}

func envelopeTypes(envs []*envelope.Envelope) []envelope.EnvelopeType {
	types := make([]envelope.EnvelopeType, len(envs))
	for i, env := range envs {
		types[i] = env.Type
	}
	return types
}

// buildPacket marshals an unsigned envelope bound to remote.
func buildPacket(t *testing.T, typ envelope.EnvelopeType, payload []byte, remote *net.UDPAddr) []byte {
	t.Helper()
	env := envelope.New(typ)
	env.Payload = payload
	env.SenderID = envelope.Fingerprint(remote.String())
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal %s packet: %v", typ, err)
	}
	return data
}

// bareService builds a Service over a scripted transport, for branch
// tests that never run the mesh loop.
func bareService(fc *fakeConn, st Store, sink mesh.EventSink) *Service {
	meshSrv := &mesh.Server{Conn: fc}
	if sink != nil {
		meshSrv.SetEventSink(sink)
	}
	return &Service{
		mesh:          meshSrv,
		store:         st,
		mode:          wiringModeFor(st, nil),
		offerSentAt:   make(map[string]time.Time),
		refusedOffers: make(map[refusedOfferKey]struct{}),
		retries:       make(map[string]*retryEntry),
	}
}

// newServiceNode starts a real mesh server and plugs a messaging service
// into it. A store implementing ContactStore is wired as both stores,
// like production; other stores keep the contact gate disabled.
func newServiceNode(t *testing.T, name string, st Store) (*mesh.Server, *Service) {
	t.Helper()
	meshSrv, err := mesh.New(0, name, mesh.ModeNode)
	if err != nil {
		t.Fatalf("create mesh node %s: %v", name, err)
	}
	t.Cleanup(func() { meshSrv.Close() })
	contacts, _ := st.(ContactStore)
	return meshSrv, New(meshSrv, st, contacts)
}

// seedContact inserts a contact row in the given state, for tests that
// exercise the emission gate.
func seedContact(t *testing.T, contacts ContactStore, contactID string, state store.ContactState) {
	t.Helper()
	contact := store.Contact{ID: contactID, Name: contactID, State: state}
	if _, err := contacts.UpsertContact(contact); err != nil {
		t.Fatalf("seed contact %s: %v", contactID, err)
	}
}

// forgedPeer is a raw UDP peer with its own identity, signing every
// envelope it sends like a real node would.
type forgedPeer struct {
	conn    *net.UDPConn
	address string
	id      *identity.Identity
	mesh    *mesh.Server
}

func (p *forgedPeer) write(t *testing.T, env *envelope.Envelope) {
	t.Helper()
	env.SenderID = p.id.ID()
	recipientFP, fpErr := identity.ParseFingerprintHex(p.mesh.OwnFingerprint())
	if fpErr != nil {
		t.Fatalf("parse server fingerprint: %v", fpErr)
	}
	env.RecipientID = recipientFP
	env.Flags |= envelope.FlagsSigned
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal forged envelope: %v", err)
	}
	data = append(data, p.id.Sign(data)...)
	dst, err := net.ResolveUDPAddr("udp", serverAddress(p.mesh))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}
	if _, err := p.conn.WriteToUDP(data, dst); err != nil {
		t.Fatalf("write forged envelope: %v", err)
	}
}

func serverAddress(meshSrv *mesh.Server) string {
	return ipv4Address(meshSrv)
}

// handshakePeer connects meshSrv to a fresh UDP peer and completes HELLO.
func handshakePeer(t *testing.T, meshSrv *mesh.Server, name string, peerCount int) *forgedPeer {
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
	peer := &forgedPeer{conn: conn, address: conn.LocalAddr().String(), id: id, mesh: meshSrv}
	if err := meshSrv.Connect(peer.address); err != nil {
		t.Fatalf("Connect(%s): %v", peer.address, err)
	}
	payload, err := envelope.EncodeHelloObserved(mesh.ModeNode, name, peerCount, id.PublicKey(), "")
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	peer.write(t, &envelope.Envelope{Type: envelope.HELLO, Payload: payload})
	return peer
}

// waitPeerInfo blocks until meshSrv lists the named connected peer.
func waitPeerInfo(t *testing.T, meshSrv *mesh.Server, name string) mesh.PeerInfo {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, peer := range meshSrv.PeerInfos() {
			if peer.Name == name {
				return peer
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer %q not learned: %+v", name, meshSrv.PeerInfos())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// fakeStore is a scripted Store for delivery branch tests.
type fakeStore struct {
	failErr      error
	failChanged  bool
	failCalls    int
	deliverErr   error
	pending      []store.Message
	pendingErr   error
	recordErr    error
	recordedRaws [][]byte
}

func (f *fakeStore) Record(_, _, _, _, _ string, raw []byte) (store.Message, bool, error) {
	if f.recordErr != nil {
		return store.Message{}, false, f.recordErr
	}
	f.recordedRaws = append(f.recordedRaws, raw)
	return store.Message{}, true, nil
}

func (f *fakeStore) RecordIncoming(store.IncomingMessage) (store.Message, bool, error) {
	return store.Message{}, true, nil
}

func (f *fakeStore) CountLimbo(string) (int, error) { return 0, nil }

func (f *fakeStore) OutgoingSeqs(string) (map[string]uint64, error) { return nil, nil }

func (f *fakeStore) DeleteMessagesBySender(string) error { return nil }

func (f *fakeStore) RevealLimbo(string) error { return nil }

func (f *fakeStore) Deliver(string) error { return f.deliverErr }

func (f *fakeStore) Fail(string) (bool, error) {
	f.failCalls++
	return f.failChanged, f.failErr
}

func (f *fakeStore) Pending(_ string) ([]store.Message, error) {
	return f.pending, f.pendingErr
}

func (f *fakeStore) FailedOutgoingTo(_ string) ([]store.Message, error) {
	return nil, nil
}

func (f *fakeStore) Revive(_ string) (bool, error) {
	return false, nil
}

// fakeSink captures published events.
type fakeSink struct{ events []mesh.Event }

func (s *fakeSink) Publish(event mesh.Event) { s.events = append(s.events, event) }

// recordingStore captures recorded messages for assertions.
type recordingStore struct {
	mu       sync.Mutex
	messages []string
	senders  []string
}

func (r *recordingStore) Record(sender, recipient, message, checksum, sentAt string, _ []byte) (store.Message, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.senders = append(r.senders, sender)
	r.messages = append(r.messages, message)
	return store.Message{
		Sender:    sender,
		Recipient: recipient,
		Message:   message,
		Checksum:  checksum,
		SentAt:    sentAt,
	}, true, nil
}

func (r *recordingStore) RecordIncoming(incoming store.IncomingMessage) (store.Message, bool, error) {
	stored, inserted, err := r.Record(incoming.Sender, incoming.Recipient,
		incoming.Message, incoming.Checksum, incoming.SentAt, incoming.RawEnvelope)
	stored.Status = store.StatusPending
	if incoming.Limbo {
		stored.Status = store.StatusQuarantined
	}
	return stored, inserted, err
}

func (r *recordingStore) CountLimbo(string) (int, error) { return 0, nil }

func (r *recordingStore) OutgoingSeqs(string) (map[string]uint64, error) { return nil, nil }

func (r *recordingStore) DeleteMessagesBySender(string) error { return nil }

func (r *recordingStore) RevealLimbo(string) error { return nil }

func (r *recordingStore) Deliver(string) error { return nil }

func (r *recordingStore) Fail(string) (bool, error) { return true, nil }

func (r *recordingStore) Pending(_ string) ([]store.Message, error) {
	return nil, nil
}

func (r *recordingStore) FailedOutgoingTo(_ string) ([]store.Message, error) {
	return nil, nil
}

func (r *recordingStore) Revive(_ string) (bool, error) {
	return false, nil
}

func (r *recordingStore) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.messages...)
}

func (r *recordingStore) lastSender() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.senders) == 0 {
		return ""
	}
	return r.senders[len(r.senders)-1]
}

// ipv4Address returns the server endpoint on IPv4 loopback: the listener
// binds a wildcard IPv6 socket, which cannot be a write target.
func ipv4Address(meshSrv *mesh.Server) string {
	port := meshSrv.Conn.LocalAddr().(*net.UDPAddr).Port
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// bindTestIdentity gives a test service its own user identity (root of
// its user fingerprint) and announces it to the mesh, mirroring Unlock.
// The tests avoid the passphrase store path here.
func bindTestIdentity(t *testing.T, meshSrv *mesh.Server, svc *Service) string {
	t.Helper()
	generated, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate user identity: %v", err)
	}
	svc.userMu.Lock()
	svc.userIdentity = generated
	svc.userMu.Unlock()
	meshSrv.SetUserIdentity(generated)
	return mesh.FingerprintHex(generated.PublicKey())
}

// waitPeerUserID waits until a bound peer is visible with the given
// user fingerprint (UserID set by the mesh USER_BINDING exchange).
func waitPeerUserID(t *testing.T, meshSrv *mesh.Server, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		for _, peer := range meshSrv.PeerInfos() {
			if peer.UserID == want {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer with user id %s not bound: %+v", want, meshSrv.PeerInfos())
		}
		time.Sleep(10 * time.Millisecond)
	}
}
