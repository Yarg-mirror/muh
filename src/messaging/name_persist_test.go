package messaging

import (
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func storedContactName(t *testing.T, st *store.Store, contactID string) store.Contact {
	t.Helper()
	contact, found, err := st.GetContact(contactID)
	if err != nil || !found {
		t.Fatalf("get contact %s: found=%v err=%v", contactID, found, err)
	}
	return contact
}

// TestPeerLearnedPersistsContactName covers the direct hook: a
// name announced at handshake is written to the stored contact so
// it survives the peer disconnecting, and later renames overwrite.
func TestPeerLearnedPersistsContactName(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	meshSrv := &mesh.Server{Conn: newFakeConn()}
	svc := New(meshSrv, st, st)
	bobID := strings.Repeat("ab", 16)
	if _, err := st.UpsertContact(store.Contact{
		ID: bobID, State: store.ContactStateAccepted,
	}); err != nil {
		t.Fatalf("seed contact: %v", err)
	}
	remote := mustUDPAddr(t, "127.0.0.1:34599")
	svc.peerLearned(remote, "bob", bobID)
	if got := storedContactName(t, st, bobID); got.Name != "bob" {
		t.Fatalf("learned name not persisted: got %q, want bob", got.Name)
	}
	svc.peerLearned(remote, "robert", bobID)
	if got := storedContactName(t, st, bobID); got.Name != "robert" {
		t.Fatalf("rename not persisted: got %q, want robert", got.Name)
	}
	svc.peerLearned(remote, "", bobID)
	svc.peerLearned(remote, remote.String(), bobID)
	if got := storedContactName(t, st, bobID); got.Name != "robert" {
		t.Fatalf("empty/address name overwrote stored name: got %q", got.Name)
	}
	if got := storedContactName(t, st, bobID); got.State != store.ContactStateAccepted {
		t.Fatalf("name update changed state: got %q", got.State)
	}
	unknownID := strings.Repeat("cd", 16)
	svc.peerLearned(remote, "mallory", unknownID)
	if _, found, err := st.GetContact(unknownID); err != nil || found {
		t.Fatalf("unknown peer created a contact: found=%v err=%v", found, err)
	}
}

// TestHandshakePersistsContactName is the end-to-end path: a real
// HELLO handshake announcing a new name updates the stored contact.
func TestHandshakePersistsContactName(t *testing.T) {
	alphaStore, err := store.Open(filepath.Join(t.TempDir(), "alpha.db"))
	if err != nil {
		t.Fatalf("open alpha store: %v", err)
	}
	defer alphaStore.Close()
	bravoStore, err := store.Open(filepath.Join(t.TempDir(), "bravo.db"))
	if err != nil {
		t.Fatalf("open bravo store: %v", err)
	}
	defer bravoStore.Close()
	alphaMesh, _ := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, _ := newServiceNode(t, "bravo", bravoStore)
	alphaFingerprint := mesh.FingerprintHex(alphaMesh.OwnPublicKey())
	bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())
	if _, err := bravoStore.UpsertContact(store.Contact{
		ID: alphaFingerprint, Name: "formerly",
		State: store.ContactStateAccepted,
	}); err != nil {
		t.Fatalf("seed alpha contact: %v", err)
	}
	if _, err := alphaStore.UpsertContact(store.Contact{
		ID: bravoFingerprint, Name: "bravo",
		State: store.ContactStateAccepted,
	}); err != nil {
		t.Fatalf("seed bravo contact: %v", err)
	}
	port := bravoMesh.Conn.LocalAddr().(*net.UDPAddr).Port
	bravoAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	go alphaMesh.Serve()
	go bravoMesh.Serve()
	if err := alphaMesh.Connect(bravoAddr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	waitPeerName(t, bravoMesh, "alpha")
	deadline := time.Now().Add(2 * time.Second)
	for {
		contact := storedContactName(t, bravoStore, alphaFingerprint)
		if contact.Name == "alpha" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("handshake rename not persisted: got %q, want alpha",
				contact.Name)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
