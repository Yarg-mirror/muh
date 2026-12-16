package mesh

import (
	"net/netip"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

// prepareServerWithIdentity returns a fake server whose transport identity is set.
func prepareServerWithIdentity(t *testing.T) (*Server, *fakeConn) {
	t.Helper()
	fc := newFakeConn()
	srv := fakeServer(fc)
	srv.identity, _ = identity.Generate()
	return srv, fc
}

// TestSendUserBindingWithHello verifies that a HELLO sent while a user
// identity is set also emits a USER_BINDING (same destination).
func TestSendUserBindingWithHello(t *testing.T) {
	srv, fc := prepareServerWithIdentity(t)
	userID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate user: %v", err)
	}
	srv.SetUserIdentity(userID)
	remote := mustUDPAddr(t, "203.0.113.5:34568")

	if err := srv.sendHello(remote, envelope.HELLO); err != nil {
		t.Fatalf("sendHello: %v", err)
	}
	found := false
	for _, env := range fc.writtenEnvelopes(t) {
		if env.Type != envelope.USER_BINDING {
			continue
		}
		payload, err := envelope.DecodeUserBinding(env.Payload)
		if err != nil {
			t.Fatalf("decode binding: %v", err)
		}
		if string(payload.UserPub) != string(userID.PublicKey()) {
			t.Fatal("binding user pubkey mismatch")
		}
		found = true
	}
	if !found {
		t.Fatal("HELLO out did not carry a USER_BINDING")
	}
}

// TestBroadcastUserBindingToConnectedPeers verifies that SetUserIdentity
// sends a binding to already connected peers.
func TestBroadcastUserBindingToConnectedPeers(t *testing.T) {
	srv, fc := prepareServerWithIdentity(t)
	userID, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate user: %v", err)
	}
	remote := mustUDPAddr(t, "203.0.113.6:34568")
	srv.peers[netip.MustParseAddrPort(remote.String())] = &peer{
		addr:      remote,
		name:      "peer",
		mode:      ModeNode,
		pubKey:    srv.identity.PublicKey(),
		connected: true,
	}

	srv.SetUserIdentity(userID)
	found := false
	for _, env := range fc.writtenEnvelopes(t) {
		if env.Type == envelope.USER_BINDING {
			found = true
		}
	}
	if !found {
		t.Fatal("SetUserIdentity did not broadcast a USER_BINDING")
	}
}
