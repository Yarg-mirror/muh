package messaging

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

type contactPair struct {
	alice, bob                 *Service
	aliceMesh, bobMesh         *mesh.Server
	aliceStore, bobStore       *store.Store
	aliceIdentity, bobIdentity *identity.Identity
	aliceIDHex, bobIDHex       string
}

// newContactPair wires two nodes with contact stores and completes their
// handshake. bobMode selects the mode bob announces in HELLO.
func newContactPair(t *testing.T, bobMode mesh.NodeMode) contactPair {
	t.Helper()
	aliceStore := openContactStore(t, "alice")
	bobStore := openContactStore(t, "bob")
	pair := contactPair{
		aliceStore: aliceStore,
		bobStore:   bobStore,
		aliceMesh:  startNode(t, "alice"),
		bobMesh:    startNodeWithMode(t, "bob", bobMode),
	}
	pair.aliceIdentity = setNodeIdentity(t, pair.aliceMesh)
	pair.bobIdentity = setNodeIdentity(t, pair.bobMesh)
	pair.alice = New(pair.aliceMesh, aliceStore, aliceStore)
	pair.bob = New(pair.bobMesh, bobStore, contactStoreForMode(bobMode, bobStore))
	pair.aliceIDHex = mesh.FingerprintHex(pair.aliceIdentity.PublicKey())
	pair.bobIDHex = mesh.FingerprintHex(pair.bobIdentity.PublicKey())
	go pair.aliceMesh.Serve()
	go pair.bobMesh.Serve()
	bobPort := pair.bobMesh.Conn.LocalAddr().(*net.UDPAddr).Port
	if err := pair.aliceMesh.Connect(fmt.Sprintf("127.0.0.1:%d", bobPort)); err != nil {
		t.Fatalf("alice connect bob: %v", err)
	}
	waitPeerInfo(t, pair.aliceMesh, "bob")
	waitPeerInfo(t, pair.bobMesh, "alice")
	return pair
}

func openContactStore(t *testing.T, name string) *store.Store {
	t.Helper()
	messageStore, err := store.Open(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatalf("open %s store: %v", name, err)
	}
	t.Cleanup(func() { messageStore.Close() })
	return messageStore
}

func startNode(t *testing.T, name string) *mesh.Server {
	t.Helper()
	return startNodeWithMode(t, name, mesh.ModeNode)
}

func startNodeWithMode(t *testing.T, name string, mode mesh.NodeMode) *mesh.Server {
	t.Helper()
	meshSrv, err := mesh.New(0, name, mode)
	if err != nil {
		t.Fatalf("new %s: %v", name, err)
	}
	t.Cleanup(func() { meshSrv.Close() })
	return meshSrv
}

func setNodeIdentity(t *testing.T, meshSrv *mesh.Server) *identity.Identity {
	t.Helper()
	nodeIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate identity: %v", err)
	}
	meshSrv.SetIdentity(nodeIdentity)
	return nodeIdentity
}

// contactStoreForMode mirrors production wiring: a headless node has no
// contact store, so offers degrade to no-ops.
func contactStoreForMode(mode mesh.NodeMode, contacts ContactStore) ContactStore {
	if mode == mesh.ModeHeadless {
		return nil
	}
	return contacts
}

func seedCandidate(t *testing.T, srvStore *store.Store, publicKey ed25519.PublicKey, name string) {
	t.Helper()
	contact := store.Contact{
		ID:     mesh.FingerprintHex(publicKey),
		Name:   name,
		Pubkey: base64.StdEncoding.EncodeToString(publicKey),
		State:  store.ContactStateCandidate,
	}
	if _, err := srvStore.UpsertContact(contact); err != nil {
		t.Fatalf("seed candidate %s: %v", name, err)
	}
}

func waitContactState(t *testing.T, srvStore *store.Store, contactID string, wantState store.ContactState) {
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
	pair := newContactPair(t, mesh.ModeNode)
	seedCandidate(t, pair.aliceStore, pair.bobIdentity.PublicKey(), "bob")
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

func TestContactOfferRefusedPersistsAndIgnoresReplay(t *testing.T) {
	pair := newContactPair(t, mesh.ModeNode)
	seedCandidate(t, pair.aliceStore, pair.bobIdentity.PublicKey(), "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice propose: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateIncoming)
	if err := pair.bob.RefuseContact(pair.aliceIDHex); err != nil {
		t.Fatalf("bob refuse: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateRefused)
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice re-propose: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	contact, found, err := pair.bobStore.GetContact(pair.aliceIDHex)
	if err != nil || !found || contact.State != store.ContactStateRefused {
		t.Fatalf("bob contact after replay: %+v found=%v err=%v, want refused",
			contact, found, err)
	}
}

func TestContactRefusedReofferWithNewNonceReprompts(t *testing.T) {
	pair := newContactPair(t, mesh.ModeNode)
	seedCandidate(t, pair.aliceStore, pair.bobIdentity.PublicKey(), "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice propose: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateIncoming)
	if err := pair.bob.RefuseContact(pair.aliceIDHex); err != nil {
		t.Fatalf("bob refuse: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateRefused)
	if err := pair.aliceStore.DeleteContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice delete outgoing row: %v", err)
	}
	seedCandidate(t, pair.aliceStore, pair.bobIdentity.PublicKey(), "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice re-propose new nonce: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateIncoming)
}

// TestRefusedOfferRejectsAndPeerDropsOutgoing pins the bounded
// refusal signal: a resent offer carrying the refused nonce draws
// one REJECT, and the requester silently drops its outgoing row.
func TestRefusedOfferRejectsAndPeerDropsOutgoing(t *testing.T) {
	pair := newContactPair(t, mesh.ModeNode)
	seedCandidate(t, pair.aliceStore, pair.bobIdentity.PublicKey(), "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice propose: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateIncoming)
	if err := pair.bob.RefuseContact(pair.aliceIDHex); err != nil {
		t.Fatalf("bob refuse: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateRefused)
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice re-propose: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, found, err := pair.aliceStore.GetContact(pair.bobIDHex)
		if err != nil {
			t.Fatalf("alice contact lookup: %v", err)
		}
		if !found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("alice outgoing row still present after refused reject")
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateRefused)
}

func TestUnrefuseContactDeletesRefusedRow(t *testing.T) {
	pair := newContactPair(t, mesh.ModeNode)
	seedCandidate(t, pair.aliceStore, pair.bobIdentity.PublicKey(), "bob")
	if err := pair.alice.OfferContact(pair.bobIDHex); err != nil {
		t.Fatalf("alice propose: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateIncoming)
	if err := pair.bob.RefuseContact(pair.aliceIDHex); err != nil {
		t.Fatalf("bob refuse: %v", err)
	}
	waitContactState(t, pair.bobStore, pair.aliceIDHex, store.ContactStateRefused)
	if err := pair.bob.UnrefuseContact(pair.aliceIDHex); err != nil {
		t.Fatalf("bob unrefuse: %v", err)
	}
	if _, found, err := pair.bobStore.GetContact(pair.aliceIDHex); err != nil || found {
		t.Fatalf("bob contact after unrefuse: found=%v err=%v, want deleted", found, err)
	}
	if err := pair.bob.UnrefuseContact(pair.aliceIDHex); err == nil {
		t.Fatalf("second unrefuse: want error, got nil")
	}
}

func TestOfferContactToHeadlessPeerDropsRowWithoutSending(t *testing.T) {
	pair := newContactPair(t, mesh.ModeHeadless)
	seedCandidate(t, pair.aliceStore, pair.bobIdentity.PublicKey(), "bob")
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
	pair := newContactPair(t, mesh.ModeHeadless)
	seedCandidate(t, pair.aliceStore, pair.bobIdentity.PublicKey(), "bob")
	bobInfo := waitPeerInfo(t, pair.aliceMesh, "bob")
	bobAddr, err := net.ResolveUDPAddr("udp", bobInfo.Address)
	if err != nil {
		t.Fatalf("resolve bob address %q: %v", bobInfo.Address, err)
	}
	pair.alice.maybeOfferContact(bobAddr)
	if _, found, err := pair.aliceStore.GetContact(pair.bobIDHex); err != nil || found {
		t.Fatalf("alice contact after headless handshake: found=%v err=%v, want deleted", found, err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, found, err := pair.bobStore.GetContact(pair.aliceIDHex); err != nil || found {
		t.Fatalf("bob received offer at handshake: found=%v err=%v", found, err)
	}
}

func TestHeadlessPeerGuardKeepsAcceptedContact(t *testing.T) {
	pair := newContactPair(t, mesh.ModeHeadless)
	accepted := store.Contact{
		ID:     pair.bobIDHex,
		Name:   "bob",
		Pubkey: base64.StdEncoding.EncodeToString(pair.bobIdentity.PublicKey()),
		State:  store.ContactStateAccepted,
	}
	if _, err := pair.aliceStore.UpsertContact(accepted); err != nil {
		t.Fatalf("seed accepted contact: %v", err)
	}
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
	pair := newContactPair(t, mesh.ModeNode)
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
