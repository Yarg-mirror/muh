package server

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/store"
)

func peerPubKey(t *testing.T, srv *Server, addr string) (pub []byte, has bool, found bool) {
	t.Helper()
	srv.mu.RLock()
	defer srv.mu.RUnlock()
	peer, ok := srv.peers[addr]
	if !ok {
		return nil, false, false
	}
	return peer.pubKey[:], peer.hasPubKey, true
}

func signedHello(t *testing.T, sender *Server, remote *net.UDPAddr, name string, pub []byte) []byte {
	t.Helper()
	payload, err := envelope.EncodeHello(ModeNode, name, 0, pub)
	if err != nil {
		t.Fatalf("EncodeHello: %v", err)
	}
	env := &envelope.Envelope{Type: envelope.HELLO, Payload: payload}
	data, err := sender.encodeEnvelope(remote, env)
	if err != nil {
		t.Fatalf("encodeEnvelope: %v", err)
	}
	return data
}

func waitPeerNamed(t *testing.T, srv *Server, name string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.RLock()
		for _, peer := range srv.peers {
			if peer.name == name && peer.connected {
				srv.mu.RUnlock()
				return
			}
		}
		srv.mu.RUnlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("peer %q not learned within deadline", name)
}

func peerPubKeyByName(t *testing.T, srv *Server, name string) (pub []byte, has bool, found bool) {
	t.Helper()
	srv.mu.RLock()
	defer srv.mu.RUnlock()
	for _, peer := range srv.peers {
		if peer.name == name {
			return peer.pubKey[:], peer.hasPubKey, true
		}
	}
	return nil, false, false
}

func TestSignedHelloLearnsPubKey(t *testing.T) {
	aliceID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate alice identity: %v", err)
	}
	alice, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New alice: %v", err)
	}
	defer alice.Close()
	alice.SetIdentity(aliceID)
	bob, err := New(0, nil, "bob", ModeNode)
	if err != nil {
		t.Fatalf("New bob: %v", err)
	}
	defer bob.Close()
	go alice.Serve()
	go bob.Serve()
	bobPort := bob.Conn.LocalAddr().(*net.UDPAddr).Port
	if err := alice.Connect(fmt.Sprintf("127.0.0.1:%d", bobPort)); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	waitPeerNamed(t, bob, "alice")
	pub, has, found := peerPubKeyByName(t, bob, "alice")
	if !found || !has {
		t.Fatalf("bob peer for alice: found=%v hasPubKey=%v", found, has)
	}
	if !bytes.Equal(pub, aliceID.PublicKey()) {
		t.Fatalf("bob learned pubkey %x, want alice %x", pub, aliceID.PublicKey())
	}
}

func TestSignedHelloWrongKeyRejected(t *testing.T) {
	aliceID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate alice identity: %v", err)
	}
	eveID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate eve identity: %v", err)
	}
	bob, err := New(0, nil, "bob", ModeNode)
	if err != nil {
		t.Fatalf("New bob: %v", err)
	}
	defer bob.Close()
	eve, err := New(0, nil, "eve", ModeNode)
	if err != nil {
		t.Fatalf("New eve: %v", err)
	}
	defer eve.Close()
	eve.SetIdentity(eveID)
	bobAddr := bob.Conn.LocalAddr().(*net.UDPAddr)
	eveAddr := mustUDPAddr(t, "127.0.0.1:59991")
	data := signedHello(t, eve, bobAddr, "alice", aliceID.PublicKey())
	bob.handleDatagram(eveAddr, data)
	if _, _, found := peerPubKey(t, bob, eveAddr.String()); found {
		t.Fatal("bob learned a peer from a HELLO signed by the wrong key")
	}
}

func TestSignedHelloTamperedSignatureRejected(t *testing.T) {
	aliceID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate alice identity: %v", err)
	}
	alice, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New alice: %v", err)
	}
	defer alice.Close()
	alice.SetIdentity(aliceID)
	bob, err := New(0, nil, "bob", ModeNode)
	if err != nil {
		t.Fatalf("New bob: %v", err)
	}
	defer bob.Close()
	bobAddr := bob.Conn.LocalAddr().(*net.UDPAddr)
	aliceAddr := mustUDPAddr(t, "127.0.0.1:59992")
	data := signedHello(t, alice, bobAddr, "alice", aliceID.PublicKey())
	data[len(data)-1] ^= 1
	bob.handleDatagram(aliceAddr, data)
	if _, _, found := peerPubKey(t, bob, aliceAddr.String()); found {
		t.Fatal("bob learned a peer from a tampered signed HELLO")
	}
}

func TestHelloKeyChangeRejected(t *testing.T) {
	aliceID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate alice identity: %v", err)
	}
	eveID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate eve identity: %v", err)
	}
	bob, err := New(0, nil, "bob", ModeNode)
	if err != nil {
		t.Fatalf("New bob: %v", err)
	}
	defer bob.Close()
	alice, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New alice: %v", err)
	}
	defer alice.Close()
	alice.SetIdentity(aliceID)
	eve, err := New(0, nil, "eve", ModeNode)
	if err != nil {
		t.Fatalf("New eve: %v", err)
	}
	defer eve.Close()
	eve.SetIdentity(eveID)
	bobAddr := bob.Conn.LocalAddr().(*net.UDPAddr)
	sharedAddr := mustUDPAddr(t, "127.0.0.1:59993")
	bob.handleDatagram(sharedAddr, signedHello(t, alice, bobAddr, "alice", aliceID.PublicKey()))
	pub, has, found := peerPubKey(t, bob, sharedAddr.String())
	if !found || !has || !bytes.Equal(pub, aliceID.PublicKey()) {
		t.Fatalf("initial learn: found=%v hasPubKey=%v pub=%x", found, has, pub)
	}
	bob.handleDatagram(sharedAddr, signedHello(t, eve, bobAddr, "alice", eveID.PublicKey()))
	pub, _, _ = peerPubKey(t, bob, sharedAddr.String())
	if !bytes.Equal(pub, aliceID.PublicKey()) {
		t.Fatal("bob replaced the learned pubkey after a key change")
	}
}

func TestSetIdentityReplacesEphemeral(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()
	if srv.ID() == [16]byte{} {
		t.Fatal("default identity ID is zero")
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv.SetIdentity(id)
	if srv.ID() != id.ID() {
		t.Fatalf("ID after SetIdentity = %x, want %x", srv.ID(), id.ID())
	}
}

func TestSetIdentityLogsDurableIDNotEphemeral(t *testing.T) {
	prev := log.Default()
	t.Cleanup(func() { log.SetDefault(prev) })
	var buf bytes.Buffer
	log.SetDefault(log.NewLogger(&buf, "info"))

	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()
	ephemeralID := fmt.Sprintf("%x", srv.ID())

	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv.SetIdentity(id)

	out := buf.String()
	if !strings.Contains(out, fmt.Sprintf("%x", id.ID())) {
		t.Fatalf("log missing durable identity id %x: %q", id.ID(), out)
	}
	if strings.Contains(out, ephemeralID) {
		t.Fatalf("log contains ephemeral identity id %s: %q", ephemeralID, out)
	}
}

type countingStore struct {
	fakeStore
	records    int
	deliveries int
	lastAck    string
}

func (c *countingStore) Record(sender, _, _, checksum, _ string, _ []byte) (store.Message, bool, error) {
	c.records++
	c.lastAck = checksum
	return store.Message{Sender: sender, Checksum: checksum}, true, nil
}

func (c *countingStore) Deliver(checksum string) error {
	c.deliveries++
	c.lastAck = checksum
	return nil
}

func learnedPair(t *testing.T) (alice, bob *Server, aliceID, bobID *identity.Identity, aliceAddr, bobAddr *net.UDPAddr) {
	t.Helper()
	aliceID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate alice: %v", err)
	}
	bobID, err = identity.Generate()
	if err != nil {
		t.Fatalf("Generate bob: %v", err)
	}
	alice, err = New(0, &countingStore{}, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New alice: %v", err)
	}
	t.Cleanup(func() { alice.Close() })
	alice.SetIdentity(aliceID)
	bob, err = New(0, &countingStore{}, "bob", ModeNode)
	if err != nil {
		t.Fatalf("New bob: %v", err)
	}
	t.Cleanup(func() { bob.Close() })
	bob.SetIdentity(bobID)
	aliceAddr = mustUDPAddr(t, "127.0.0.1:59994")
	bobAddr = mustUDPAddr(t, "127.0.0.1:59995")
	bob.handleDatagram(aliceAddr, signedHello(t, alice, bobAddr, "alice", aliceID.PublicKey()))
	alice.handleDatagram(bobAddr, signedHello(t, bob, aliceAddr, "bob", bobID.PublicKey()))
	return alice, bob, aliceID, bobID, aliceAddr, bobAddr
}

func TestUnsignedMsgFromPubKeyPeerRejectedSignedAccepted(t *testing.T) {
	alice, bob, aliceID, bobID, aliceAddr, bobAddr := learnedPair(t)
	rec := bob.store.(*countingStore)

	forged := &envelope.Envelope{Type: envelope.MSG, Payload: []byte("forged")}
	forged.SenderID = aliceID.ID()
	forged.RecipientID = bobID.ID()
	forged.Timestamp = time.Now().UTC()
	raw, err := forged.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary forged: %v", err)
	}
	bob.handleDatagram(aliceAddr, raw)
	if rec.records != 0 {
		t.Fatalf("unsigned MSG from pubkey-known peer recorded %d messages, want 0", rec.records)
	}

	env := &envelope.Envelope{Type: envelope.MSG, Payload: []byte("hello")}
	data, err := alice.encodeEnvelope(bobAddr, env)
	if err != nil {
		t.Fatalf("encodeEnvelope signed MSG: %v", err)
	}
	if !env.Signed() {
		t.Fatal("MSG envelope not marked signed")
	}
	bob.handleDatagram(aliceAddr, data)
	if rec.records != 1 {
		t.Fatalf("signed MSG recorded %d messages, want 1", rec.records)
	}
}

func TestForgedMsgAckRejectedValidAckDelivers(t *testing.T) {
	alice, bob, _, _, aliceAddr, bobAddr := learnedPair(t)
	aliceRec := alice.store.(*countingStore)
	if err := alice.SendMsg(bobAddr.String(), "hello"); err != nil {
		t.Fatalf("SendMsg: %v", err)
	}
	checksum := aliceRec.lastAck
	if checksum == "" {
		t.Fatal("outgoing MSG not recorded with a checksum")
	}

	eveID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate eve: %v", err)
	}
	eve, err := New(0, nil, "eve", ModeNode)
	if err != nil {
		t.Fatalf("New eve: %v", err)
	}
	defer eve.Close()
	eve.SetIdentity(eveID)
	ackPayload, err := envelope.EncodeAck(checksum)
	if err != nil {
		t.Fatalf("EncodeAck: %v", err)
	}
	forgedAck := &envelope.Envelope{Type: envelope.MSG_ACK, Payload: ackPayload}
	forgedData, err := eve.encodeEnvelope(bobAddr, forgedAck)
	if err != nil {
		t.Fatalf("encodeEnvelope forged ACK: %v", err)
	}
	alice.handleDatagram(bobAddr, forgedData)
	if aliceRec.deliveries != 0 {
		t.Fatalf("forged MSG_ACK marked delivered %d times, want 0", aliceRec.deliveries)
	}

	validAck := &envelope.Envelope{Type: envelope.MSG_ACK, Payload: ackPayload}
	validData, err := bob.encodeEnvelope(aliceAddr, validAck)
	if err != nil {
		t.Fatalf("encodeEnvelope valid ACK: %v", err)
	}
	alice.handleDatagram(bobAddr, validData)
	if aliceRec.deliveries != 1 {
		t.Fatalf("valid MSG_ACK delivered %d times, want 1", aliceRec.deliveries)
	}
}

func TestSendMsgSignedSizeBoundary(t *testing.T) {
	alice, _, _, _, _, bobAddr := learnedPair(t)
	if err := alice.SendMsg(bobAddr.String(), strings.Repeat("a", 1086)); err != nil {
		t.Fatalf("1086-byte message must fit a signed envelope: %v", err)
	}
	err := alice.SendMsg(bobAddr.String(), strings.Repeat("a", 1087))
	if !errors.Is(err, ErrMessageTooLarge) {
		t.Fatalf("1087-byte message error = %v, want ErrMessageTooLarge", err)
	}
}
