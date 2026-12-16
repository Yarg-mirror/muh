package messaging

import (
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func udpAddress(t *testing.T, meshSrv *mesh.Server) *net.UDPAddr {
	t.Helper()
	port := meshSrv.Conn.LocalAddr().(*net.UDPAddr).Port
	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort("127.0.0.1",
		strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("resolve test address: %v", err)
	}
	return addr
}

func pollStoredContactName(t *testing.T, st *store.Store, contactID, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		contact := storedContactName(t, st, contactID)
		if contact.Name == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("contact %s name = %q, want %q", contactID, contact.Name, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func seedNamedContact(t *testing.T, st *store.Store, contactID, name string, state store.ContactState) {
	t.Helper()
	if _, err := st.UpsertContact(store.Contact{
		ID: contactID, Name: name, State: state,
	}); err != nil {
		t.Fatalf("seed contact %s: %v", contactID, err)
	}
}

// TestChangeNameAcceptedRoundTrip proves the arbitrated flow: an
func sendSignedChangeName(t *testing.T, fromMesh *mesh.Server, remote *net.UDPAddr, fromFingerprint, toFingerprint string, payload []byte) {
	t.Helper()
	sender, err := identity.ParseFingerprintHex(fromFingerprint)
	if err != nil {
		t.Fatalf("parse sender fingerprint: %v", err)
	}
	recipient, err := identity.ParseFingerprintHex(toFingerprint)
	if err != nil {
		t.Fatalf("parse recipient fingerprint: %v", err)
	}
	env := &envelope.Envelope{
		Type: envelope.CHANGENAME, Payload: payload,
		SenderID: sender, RecipientID: recipient,
	}
	data, err := fromMesh.EncodeEnvelope(remote, env)
	if err != nil {
		t.Fatalf("encode change name envelope: %v", err)
	}
	if _, err := fromMesh.Conn.WriteToUDP(data, remote); err != nil {
		t.Fatalf("write change name envelope: %v", err)
	}
}

// accepted contact renames through CHANGENAME, and the ACK
// carries the responder's own name back.
func TestChangeNameAcceptedRoundTrip(t *testing.T) {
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
	alphaMesh, alphaSvc := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, bravoSvc := newServiceNode(t, "bravo", bravoStore)
	alphaFingerprint := bindTestIdentity(t, alphaMesh, alphaSvc)
	bravoFingerprint := bindTestIdentity(t, bravoMesh, bravoSvc)
	bravoAddr := udpAddress(t, bravoMesh)
	go alphaMesh.Serve()
	go bravoMesh.Serve()
	if err := alphaMesh.Connect(bravoAddr.String()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	waitPeerName(t, bravoMesh, "alpha")
	waitPeerName(t, alphaMesh, "bravo")
	waitPeerUserID(t, alphaMesh, bravoFingerprint)
	waitPeerUserID(t, bravoMesh, alphaFingerprint)
	seedNamedContact(t, bravoStore, alphaFingerprint, "alpha",
		store.ContactStateAccepted)
	seedNamedContact(t, alphaStore, bravoFingerprint, "bravo-vieux",
		store.ContactStateAccepted)
	payload, err := envelope.EncodeChangeName("alpha-deux")
	if err != nil {
		t.Fatalf("encode change name: %v", err)
	}
	sendSignedChangeName(t, alphaMesh, bravoAddr, alphaFingerprint,
		bravoFingerprint, payload)
	pollStoredContactName(t, bravoStore, alphaFingerprint, "alpha-deux")
	pollStoredContactName(t, alphaStore, bravoFingerprint, "bravo")
}

// TestChangeNameIgnoredWhenNotAccepted proves a candidate
// contact cannot rename itself through CHANGENAME nor trigger
// an ACK application on the sender side.
func TestChangeNameIgnoredWhenNotAccepted(t *testing.T) {
	bravoStore, err := store.Open(filepath.Join(t.TempDir(), "bravo.db"))
	if err != nil {
		t.Fatalf("open bravo store: %v", err)
	}
	defer bravoStore.Close()
	gammaStore, err := store.Open(filepath.Join(t.TempDir(), "gamma.db"))
	if err != nil {
		t.Fatalf("open gamma store: %v", err)
	}
	defer gammaStore.Close()
	bravoMesh, bravoSvc := newServiceNode(t, "bravo", bravoStore)
	gammaMesh, gammaSvc := newServiceNode(t, "gamma", gammaStore)
	gammaFingerprint := bindTestIdentity(t, gammaMesh, gammaSvc)
	bravoFingerprint := bindTestIdentity(t, bravoMesh, bravoSvc)
	bravoAddr := udpAddress(t, bravoMesh)
	go bravoMesh.Serve()
	go gammaMesh.Serve()
	if err := gammaMesh.Connect(bravoAddr.String()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	waitPeerName(t, bravoMesh, "gamma")
	waitPeerUserID(t, bravoMesh, gammaFingerprint)
	waitPeerUserID(t, gammaMesh, bravoFingerprint)
	seedNamedContact(t, bravoStore, gammaFingerprint, "gamma",
		store.ContactStateCandidate)
	seedNamedContact(t, gammaStore, bravoFingerprint, "bravo-vieux",
		store.ContactStateAccepted)
	payload, err := envelope.EncodeChangeName("gamma-deux")
	if err != nil {
		t.Fatalf("encode change name: %v", err)
	}
	sendSignedChangeName(t, gammaMesh, bravoAddr, gammaFingerprint,
		bravoFingerprint, payload)
	time.Sleep(500 * time.Millisecond)
	if got := storedContactName(t, bravoStore, gammaFingerprint); got.Name != "gamma" {
		t.Fatalf("candidate renamed itself: got %q, want gamma", got.Name)
	}
	if got := storedContactName(t, gammaStore, bravoFingerprint); got.Name != "bravo-vieux" {
		t.Fatalf("ack applied from non-accepted: got %q", got.Name)
	}
}

func TestRenameNodeBroadcastsChangeName(t *testing.T) {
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
	alphaMesh, alphaSvc := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, bravoSvc := newServiceNode(t, "bravo", bravoStore)
	alphaFingerprint := bindTestIdentity(t, alphaMesh, alphaSvc)
	bravoFingerprint := bindTestIdentity(t, bravoMesh, bravoSvc)
	bravoAddr := udpAddress(t, bravoMesh)
	go alphaMesh.Serve()
	go bravoMesh.Serve()
	if err := alphaMesh.Connect(bravoAddr.String()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	waitPeerName(t, bravoMesh, "alpha")
	waitPeerName(t, alphaMesh, "bravo")
	waitPeerUserID(t, bravoMesh, alphaFingerprint)
	waitPeerUserID(t, alphaMesh, bravoFingerprint)
	seedNamedContact(t, bravoStore, alphaFingerprint, "ancien-alpha",
		store.ContactStateAccepted)
	seedNamedContact(t, alphaStore, bravoFingerprint, "ancien-bravo",
		store.ContactStateAccepted)
	if err := alphaSvc.RenameNode("alpha-deux"); err != nil {
		t.Fatalf("rename node: %v", err)
	}
	if got := alphaMesh.Name(); got != "alpha-deux" {
		t.Fatalf("own name after rename = %q, want alpha-deux", got)
	}
	pollStoredContactName(t, bravoStore, alphaFingerprint, "alpha-deux")
	pollStoredContactName(t, alphaStore, bravoFingerprint, "bravo")
	if err := alphaSvc.RenameNode(""); err == nil {
		t.Fatal("rename to empty name: got no error, want rejection")
	}
	if err := alphaSvc.RenameNode("0123456789abcdefg"); err == nil {
		t.Fatal("rename to overlong name: got no error, want rejection")
	}
	if got := alphaMesh.Name(); got != "alpha-deux" {
		t.Fatalf("own name after rejected renames = %q, want alpha-deux", got)
	}
}

func TestSetContactNickname(t *testing.T) {
	bravoStore, err := store.Open(filepath.Join(t.TempDir(), "bravo.db"))
	if err != nil {
		t.Fatalf("open bravo store: %v", err)
	}
	defer bravoStore.Close()
	_, svc := newServiceNode(t, "bravo", bravoStore)
	contactID := strings.Repeat("ab", 16)
	seedNamedContact(t, bravoStore, contactID, "bob",
		store.ContactStateAccepted)
	if err := svc.SetContactNickname(contactID, "bobby"); err != nil {
		t.Fatalf("set nickname: %v", err)
	}
	if got := storedContactName(t, bravoStore, contactID); got.Nickname != "bobby" {
		t.Fatalf("nickname = %q, want bobby", got.Nickname)
	}
	if err := svc.SetContactNickname(contactID, ""); err != nil {
		t.Fatalf("clear nickname: %v", err)
	}
	if got := storedContactName(t, bravoStore, contactID); got.Nickname != "" {
		t.Fatalf("nickname after clear = %q, want empty", got.Nickname)
	}
	if err := svc.SetContactNickname(strings.Repeat("cd", 16), "x"); err == nil {
		t.Fatal("set nickname on unknown contact: got no error, want rejection")
	}
	if err := svc.SetContactNickname(contactID, strings.Repeat("a", 33)); err == nil {
		t.Fatal("set overlong nickname: got no error, want rejection")
	}
}

// TestRenameNicknameScenario walks the arbitrated user story:
// A renames, B sees the new name; B sets a nickname that wins
// display; A renames again underneath; B clears the nickname
// and the latest announced name shows.
func TestRenameNicknameScenario(t *testing.T) {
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
	alphaMesh, alphaSvc := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, bravoSvc := newServiceNode(t, "bravo", bravoStore)
	alphaFingerprint := bindTestIdentity(t, alphaMesh, alphaSvc)
	bravoFingerprint := bindTestIdentity(t, bravoMesh, bravoSvc)
	bravoAddr := udpAddress(t, bravoMesh)
	go alphaMesh.Serve()
	go bravoMesh.Serve()
	if err := alphaMesh.Connect(bravoAddr.String()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	waitPeerName(t, bravoMesh, "alpha")
	waitPeerName(t, alphaMesh, "bravo")
	waitPeerUserID(t, bravoMesh, alphaFingerprint)
	waitPeerUserID(t, alphaMesh, bravoFingerprint)
	seedNamedContact(t, bravoStore, alphaFingerprint, "alpha",
		store.ContactStateAccepted)
	if err := alphaSvc.RenameNode("alpha-deux"); err != nil {
		t.Fatalf("first rename: %v", err)
	}
	pollStoredContactName(t, bravoStore, alphaFingerprint, "alpha-deux")
	if err := bravoSvc.SetContactNickname(alphaFingerprint, "mon-alpha"); err != nil {
		t.Fatalf("set nickname: %v", err)
	}
	if err := alphaSvc.RenameNode("alpha-trois"); err != nil {
		t.Fatalf("second rename: %v", err)
	}
	pollStoredContactName(t, bravoStore, alphaFingerprint, "alpha-trois")
	contact := storedContactName(t, bravoStore, alphaFingerprint)
	if contact.Nickname != "mon-alpha" {
		t.Fatalf("nickname after second rename = %q, want mon-alpha", contact.Nickname)
	}
	if err := bravoSvc.SetContactNickname(alphaFingerprint, ""); err != nil {
		t.Fatalf("clear nickname: %v", err)
	}
	contact = storedContactName(t, bravoStore, alphaFingerprint)
	if contact.Nickname != "" || contact.Name != "alpha-trois" {
		t.Fatalf("after clear: nickname=%q name=%q, want empty/alpha-trois",
			contact.Nickname, contact.Name)
	}
}
