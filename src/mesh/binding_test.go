package mesh_test

import (
	"crypto/ed25519"
	"net"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
)

// newTestServer builds a live serving mesh server.
func newTestServer(t *testing.T) *mesh.Server {
	t.Helper()
	srv, err := mesh.New(0, "server", mesh.ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	go srv.Serve()
	t.Cleanup(func() { srv.Close() })
	return srv
}

// findPeerSnapshot returns the snapshot for the given peer address.
func findPeerSnapshot(srv *mesh.Server, addr string) (mesh.PeerSnapshot, bool) {
	udpAddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return mesh.PeerSnapshot{}, false
	}
	return srv.PeerSnapshotByAddr(udpAddr)
}

// sendUserBindingFromPeer signs a USER_BINDING with the peer's transport
// key and writes it via the forged peer, returning the user identity.
func sendUserBindingFromPeer(t *testing.T, peer *forgedPeer, userID *identity.Identity) {
	t.Helper()
	transportPriv := peer.id
	userPub := userID.PublicKey()
	transportPub := transportPriv.PublicKey()
	msg := envelope.UserBindingMessage(userPub, transportPub)
	payload, err := envelope.EncodeUserBinding(envelope.UserBinding{
		UserPub:      ed25519.PublicKey(userPub),
		TransportPub: ed25519.PublicKey(transportPub),
		UserSig:      userID.Sign(msg),
	})
	if err != nil {
		t.Fatalf("EncodeUserBinding: %v", err)
	}
	env := &envelope.Envelope{Type: envelope.USER_BINDING, Payload: payload}
	peer.write(t, env)
}

func waitPeerLinked(t *testing.T, srv *mesh.Server, addr, userFP string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		snap, ok := findPeerSnapshot(srv, addr)
		if ok && snap.UserID == userFP {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer %s not linked to %s: %+v", addr, userFP, snap)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// T3B.5: payload not 128 bytes is rejected before dispatch.
func TestUserBindingBadPayloadRejected(t *testing.T) {
	srv := newTestServer(t)
	conn := listenTestUDP(t)
	defer conn.Close()
	peer := forgedPeer{conn: conn, srv: srv, id: forgedIdentity(t), address: conn.LocalAddr().String()}
	env := &envelope.Envelope{Type: envelope.USER_BINDING, Payload: []byte{1, 2, 3}}
	peer.write(t, env)
	time.Sleep(150 * time.Millisecond)
	if _, ok := findPeerSnapshot(srv, peer.address); ok {
		t.Fatal("bad USER_BINDING payload must not create a peer")
	}
}

// T3B.5: valid binding from an unknown address before any HELLO creates the peer.
func TestUserBindingAdmittedWithoutHello(t *testing.T) {
	srv := newTestServer(t)
	conn := listenTestUDP(t)
	defer conn.Close()
	peer := forgedPeer{conn: conn, srv: srv, id: forgedIdentity(t), address: conn.LocalAddr().String()}
	userID := forgedIdentity(t)
	sendUserBindingFromPeer(t, &peer, userID)
	waitPeerLinked(t, srv, peer.address, identity.FingerprintOf(userID.PublicKey()).Hex())
}

// T3B.5: a wrong userSig is ignored (no peer created).
func TestUserBindingBadUserSigIgnored(t *testing.T) {
	srv := newTestServer(t)
	conn := listenTestUDP(t)
	defer conn.Close()
	peer := forgedPeer{conn: conn, srv: srv, id: forgedIdentity(t), address: conn.LocalAddr().String()}
	userID := forgedIdentity(t)
	payload, err := envelope.EncodeUserBinding(envelope.UserBinding{
		UserPub:      userID.PublicKey(),
		TransportPub: peer.id.PublicKey(),
		UserSig:      make([]byte, ed25519.SignatureSize),
	})
	if err != nil {
		t.Fatalf("EncodeUserBinding: %v", err)
	}
	peer.write(t, &envelope.Envelope{Type: envelope.USER_BINDING, Payload: payload})
	time.Sleep(150 * time.Millisecond)
	if _, ok := findPeerSnapshot(srv, peer.address); ok {
		t.Fatal("bad userSig must not create a peer")
	}
}

func listenTestUDP(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	return conn
}

// T3C.4: same user binding from a second transport demotes the first.
func TestUserBindingMonoSessionDemotion(t *testing.T) {
	srv := newTestServer(t)
	connA := listenTestUDP(t)
	defer connA.Close()
	connB := listenTestUDP(t)
	defer connB.Close()
	peerA := forgedPeer{conn: connA, srv: srv, id: forgedIdentity(t), address: connA.LocalAddr().String()}
	peerB := forgedPeer{conn: connB, srv: srv, id: forgedIdentity(t), address: connB.LocalAddr().String()}
	userID := forgedIdentity(t)
	userFP := identity.FingerprintOf(userID.PublicKey()).Hex()

	sendUserBindingFromPeer(t, &peerA, userID)
	waitPeerLinked(t, srv, peerA.address, userFP)

	sendUserBindingFromPeer(t, &peerB, userID)
	waitPeerLinked(t, srv, peerB.address, userFP)

	// Peer A must have been demoted (UserID no longer linked).
	deadline := time.Now().Add(2 * time.Second)
	for {
		snapA, okA := findPeerSnapshot(srv, peerA.address)
		if okA && snapA.UserID == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("peer A still linked after peer B binding: %+v", snapA)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
