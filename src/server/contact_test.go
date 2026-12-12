package server

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/store"
)

type contactPair struct {
	alice      *Server
	bob        *Server
	aliceStore *store.Store
	bobStore   *store.Store
	aliceIDHex string
	bobIDHex   string
}

func newContactPair(t *testing.T) contactPair {
	t.Helper()
	aliceID, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate alice identity: %v", err)
	}
	bobID, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate bob identity: %v", err)
	}
	aliceStore, err := store.Open(filepath.Join(t.TempDir(), "alice.db"))
	if err != nil {
		t.Fatalf("open alice store: %v", err)
	}
	bobStore, err := store.Open(filepath.Join(t.TempDir(), "bob.db"))
	if err != nil {
		t.Fatalf("open bob store: %v", err)
	}
	alice, err := New(0, aliceStore, "alice", ModeNode)
	if err != nil {
		t.Fatalf("new alice: %v", err)
	}
	bob, err := New(0, bobStore, "bob", ModeNode)
	if err != nil {
		t.Fatalf("new bob: %v", err)
	}
	t.Cleanup(func() {
		alice.Close()
		bob.Close()
		aliceStore.Close()
		bobStore.Close()
	})
	alice.SetIdentity(aliceID)
	bob.SetIdentity(bobID)
	alice.SetContactStore(aliceStore)
	bob.SetContactStore(bobStore)
	go alice.Serve()
	go bob.Serve()
	bobPort := bob.Conn.LocalAddr().(*net.UDPAddr).Port
	if err := alice.Connect(fmt.Sprintf("127.0.0.1:%d", bobPort)); err != nil {
		t.Fatalf("alice connect bob: %v", err)
	}
	waitPeerNamed(t, alice, "bob")
	waitPeerNamed(t, bob, "alice")
	return contactPair{
		alice: alice, bob: bob, aliceStore: aliceStore, bobStore: bobStore,
		aliceIDHex: fingerprintHex(aliceID.PublicKey()),
		bobIDHex:   fingerprintHex(bobID.PublicKey()),
	}
}

func seedCandidate(t *testing.T, srvStore *store.Store, publicKey ed25519.PublicKey, name string) {
	t.Helper()
	contact := store.Contact{
		ID:     fingerprintHex(publicKey),
		Name:   name,
		Pubkey: base64.StdEncoding.EncodeToString(publicKey),
		State:  store.ContactStateCandidate,
	}
	if _, err := srvStore.UpsertContact(contact); err != nil {
		t.Fatalf("seed candidate %s: %v", name, err)
	}
}

func waitContactState(t *testing.T, srvStore *store.Store, contactID string, wantState string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		contact, found, err := srvStore.GetContact(contactID)
		if err == nil && found && contact.State == wantState {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	contact, found, err := srvStore.GetContact(contactID)
	t.Fatalf("contact %s state = %q found=%v err=%v, want %s", contactID, contact.State, found, err, wantState)
}

func TestContactOfferAcceptConvergesBothSides(t *testing.T) {
	pair := newContactPair(t)
	seedCandidate(t, pair.aliceStore, bobPublicKeyFromContacts(t, pair), "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice propose: %v", err)
	}
	waitContactState(t, pair.aliceStore, pair.bobIDHex, store.ContactStateOutgoing)
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateIncoming)
	if err := pair.bob.AcceptContact(pair.aliceIDHex); err != nil {
		t.Fatalf("bob accept: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateAccepted)
	waitContactState(t, pair.aliceStore, pair.bobIDHex, store.ContactStateAccepted)
}

func bobPublicKeyFromContacts(t *testing.T, pair contactPair) ed25519.PublicKey {
	t.Helper()
	// Bob's key is learned from the handshake; the candidate row is
	// seeded from the peer table instead of a pre-existing contact.
	pair.alice.mu.RLock()
	defer pair.alice.mu.RUnlock()
	for _, knownPeer := range pair.alice.peers {
		if knownPeer.hasPubKey {
			return ed25519.PublicKey(knownPeer.pubKey[:])
		}
	}
	t.Fatal("alice has no learned peer pubkey")
	return nil
}

func TestContactOfferRefusedStaysDeletedOnReplay(t *testing.T) {
	pair := newContactPair(t)
	seedCandidate(t, pair.aliceStore, bobPublicKeyFromContacts(t, pair), "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice propose: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateIncoming)
	if err := pair.bob.RefuseContact(pair.aliceIDHex); err != nil {
		t.Fatalf("bob refuse: %v", err)
	}
	if _, found, err := pair.bobStore.GetContact(pair.aliceIDHex); err != nil || found {
		t.Fatalf("bob contact after refuse: found=%v err=%v", found, err)
	}
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice re-propose: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, found, err := pair.bobStore.GetContact(pair.aliceIDHex); err != nil || found {
		t.Fatalf("bob contact after replay: found=%v err=%v", found, err)
	}
}

func markPeerHeadless(t *testing.T, srv *Server, peerName string) {
	t.Helper()
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, knownPeer := range srv.peers {
		if knownPeer.name == peerName {
			knownPeer.mode = ModeHeadless
			return
		}
	}
	t.Fatalf("peer %q not found on server", peerName)
}

func peerAddress(t *testing.T, srv *Server, peerName string) *net.UDPAddr {
	t.Helper()
	srv.mu.RLock()
	defer srv.mu.RUnlock()
	for _, knownPeer := range srv.peers {
		if knownPeer.name == peerName {
			return knownPeer.addr
		}
	}
	t.Fatalf("peer %q not found on server", peerName)
	return nil
}

func TestOfferContactToHeadlessPeerDropsRowWithoutSending(t *testing.T) {
	pair := newContactPair(t)
	seedCandidate(t, pair.aliceStore, bobPublicKeyFromContacts(t, pair), "bob")
	markPeerHeadless(t, pair.alice, "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice offer to headless peer: %v", err)
	}
	if _, found, err := pair.aliceStore.GetContact(pair.bobIDHex); err != nil || found {
		t.Fatalf("alice contact after headless offer: found=%v err=%v, want deleted", found, err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, found, err := pair.bobStore.GetContact(pair.aliceIDHex); err != nil || found {
		t.Fatalf("bob received offer meant for headless peer: found=%v err=%v", found, err)
	}
}

func TestHandshakeOfferToHeadlessPeerDropsRow(t *testing.T) {
	pair := newContactPair(t)
	seedCandidate(t, pair.aliceStore, bobPublicKeyFromContacts(t, pair), "bob")
	markPeerHeadless(t, pair.alice, "bob")
	pair.alice.maybeOfferContact(peerAddress(t, pair.alice, "bob"))
	if _, found, err := pair.aliceStore.GetContact(pair.bobIDHex); err != nil || found {
		t.Fatalf("alice contact after headless handshake: found=%v err=%v, want deleted", found, err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, found, err := pair.bobStore.GetContact(pair.aliceIDHex); err != nil || found {
		t.Fatalf("bob received offer at handshake: found=%v err=%v", found, err)
	}
}

func TestHeadlessPeerGuardKeepsAcceptedContact(t *testing.T) {
	pair := newContactPair(t)
	accepted := store.Contact{
		ID:     pair.bobIDHex,
		Name:   "bob",
		Pubkey: base64.StdEncoding.EncodeToString(bobPublicKeyFromContacts(t, pair)),
		State:  store.ContactStateAccepted,
	}
	if _, err := pair.aliceStore.UpsertContact(accepted); err != nil {
		t.Fatalf("seed accepted contact: %v", err)
	}
	markPeerHeadless(t, pair.alice, "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice offer to accepted headless peer: %v", err)
	}
	stored, found, err := pair.aliceStore.GetContact(pair.bobIDHex)
	if err != nil || !found || stored.State != store.ContactStateAccepted {
		t.Fatalf("accepted contact = %+v found=%v err=%v, want preserved accepted", stored, found, err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, found, err := pair.bobStore.GetContact(pair.aliceIDHex); err != nil || found {
		t.Fatalf("bob received offer for accepted contact: found=%v err=%v", found, err)
	}
}

func TestOfferContactSelfSilentlyIgnored(t *testing.T) {
	pair := newContactPair(t)
	selfContact := store.Contact{
		ID:    pair.aliceIDHex,
		Name:  "alice",
		State: store.ContactStateCandidate,
	}
	if _, err := pair.aliceStore.UpsertContact(selfContact); err != nil {
		t.Fatalf("seed self contact: %v", err)
	}
	if err := pair.alice.OfferContact(pair.aliceIDHex); err != nil {
		t.Fatalf("alice offer to self: %v", err)
	}
	if _, found, err := pair.aliceStore.GetContact(pair.aliceIDHex); err != nil || found {
		t.Fatalf("self contact after offer: found=%v err=%v, want deleted", found, err)
	}
}
