package messaging

import (
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func openEmissionStore(t *testing.T, filename string) *store.Store {
	t.Helper()
	messageStore, err := store.Open(filepath.Join(t.TempDir(), filename))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { messageStore.Close() })
	return messageStore
}

func connectEmissionPair(t *testing.T, alphaMesh, bravoMesh *mesh.Server) string {
	t.Helper()
	go alphaMesh.Serve()
	go bravoMesh.Serve()
	port := bravoMesh.Conn.LocalAddr().(*net.UDPAddr).Port
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if err := alphaMesh.Connect(address); err != nil {
		t.Fatalf("connect: %v", err)
	}
	waitPeerInfo(t, alphaMesh, "bravo")
	return address
}

func assertNothingReceived(t *testing.T, bravoStore *store.Store, alphaFingerprint string) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	messages, err := bravoStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("bravo messages: %v", err)
	}
	limboCount, err := bravoStore.CountLimbo(alphaFingerprint)
	if err != nil {
		t.Fatalf("bravo limbo count: %v", err)
	}
	if len(messages) != 0 || limboCount != 0 {
		t.Fatalf("bravo received %d messages, %d limbo; want none", len(messages), limboCount)
	}
}

func assertSingleFailedRow(t *testing.T, alphaStore *store.Store) {
	t.Helper()
	messages, err := alphaStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("alpha messages: %v", err)
	}
	if len(messages) != 1 || messages[0].Status != store.StatusFailed {
		t.Fatalf("alpha messages = %+v, want one failed, undelivered row", messages)
	}
}

func TestSendByAddressWithoutContactRowFailsLocally(t *testing.T) {
	alphaStore := openEmissionStore(t, "alpha.db")
	bravoStore := openEmissionStore(t, "bravo.db")
	alphaMesh, alpha := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, _ := newServiceNode(t, "bravo", bravoStore)
	address := connectEmissionPair(t, alphaMesh, bravoMesh)

	err := alpha.SendMsg(address, "hello")
	if !errors.Is(err, ErrContactNotFound) {
		t.Fatalf("SendMsg error = %v, want ErrContactNotFound", err)
	}
	assertSingleFailedRow(t, alphaStore)
	alphaFingerprint := mesh.FingerprintHex(alphaMesh.OwnPublicKey())
	assertNothingReceived(t, bravoStore, alphaFingerprint)
}

func TestSendByFingerprintWithoutContactRowFailsLocally(t *testing.T) {
	alphaStore := openEmissionStore(t, "alpha.db")
	bravoStore := openEmissionStore(t, "bravo.db")
	alphaMesh, alpha := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, _ := newServiceNode(t, "bravo", bravoStore)
	connectEmissionPair(t, alphaMesh, bravoMesh)
	bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())

	err := alpha.SendMsg(bravoFingerprint, "hello")
	if !errors.Is(err, ErrContactNotFound) {
		t.Fatalf("SendMsg error = %v, want ErrContactNotFound", err)
	}
	assertSingleFailedRow(t, alphaStore)
	alphaFingerprint := mesh.FingerprintHex(alphaMesh.OwnPublicKey())
	assertNothingReceived(t, bravoStore, alphaFingerprint)
}

func TestSendWithContactRowAnyStateEmits(t *testing.T) {
	alphaStore := openEmissionStore(t, "alpha.db")
	bravoStore := openEmissionStore(t, "bravo.db")
	alphaMesh, alpha := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, _ := newServiceNode(t, "bravo", bravoStore)
	address := connectEmissionPair(t, alphaMesh, bravoMesh)
	bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())
	seedContact(t, alphaStore, bravoFingerprint, "candidate")

	if err := alpha.SendMsg(address, "hello"); err != nil {
		t.Fatalf("SendMsg with candidate contact: %v", err)
	}
	alphaFingerprint := mesh.FingerprintHex(alphaMesh.OwnPublicKey())
	deadline := time.Now().Add(2 * time.Second)
	for {
		count, err := bravoStore.CountLimbo(alphaFingerprint)
		if err != nil {
			t.Fatalf("count limbo: %v", err)
		}
		if count == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("bravo limbo count = %d, want 1", count)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSendFirstMessageToOutgoingAndAcceptedContactEmits(t *testing.T) {
	for _, state := range []store.ContactState{
		store.ContactStateOutgoing, store.ContactStateAccepted,
	} {
		t.Run(string(state), func(t *testing.T) {
			alphaStore := openEmissionStore(t, "alpha.db")
			bravoStore := openEmissionStore(t, "bravo.db")
			alphaMesh, alpha := newServiceNode(t, "alpha", alphaStore)
			bravoMesh, _ := newServiceNode(t, "bravo", bravoStore)
			address := connectEmissionPair(t, alphaMesh, bravoMesh)
			bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())
			contact := store.Contact{
				ID: bravoFingerprint, Name: bravoFingerprint, State: state,
			}
			if state == store.ContactStateOutgoing {
				nonce, err := randomOfferNonce()
				if err != nil {
					t.Fatalf("nonce: %v", err)
				}
				contact.OfferNonce = nonce.Hex()
			}
			if _, err := alphaStore.UpsertContact(contact); err != nil {
				t.Fatalf("seed contact: %v", err)
			}
			if err := alpha.SendMsg(address, "first"); err != nil {
				t.Fatalf("SendMsg to %s contact: %v", state, err)
			}
			alphaFingerprint := mesh.FingerprintHex(alphaMesh.OwnPublicKey())
			deadline := time.Now().Add(2 * time.Second)
			for {
				count, err := bravoStore.CountLimbo(alphaFingerprint)
				if err == nil && count == 1 {
					return
				}
				if time.Now().After(deadline) {
					t.Fatalf("first message not emitted to %s contact", state)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

func TestStorelessServiceRefusesEmission(t *testing.T) {
	_, service := newServiceNode(t, "alpha", nil)
	generated, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate identity: %v", err)
	}
	fingerprint := mesh.FingerprintHex(generated.PublicKey())

	err = service.SendMsg(fingerprint, "hello")
	if !errors.Is(err, ErrContactStoreUnavailable) {
		t.Fatalf("SendMsg error = %v, want ErrContactStoreUnavailable", err)
	}
}

func TestRejectUnknownSenderFailsPendingWithoutReconnect(t *testing.T) {
	alphaStore := openEmissionStore(t, "alpha.db")
	alphaMesh, alpha := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, err := mesh.New(0, "bravo", mesh.ModeNode)
	if err != nil {
		t.Fatalf("create bravo mesh: %v", err)
	}
	t.Cleanup(func() { bravoMesh.Close() })
	New(bravoMesh, nil, nil) // storeless: every MSG draws REJECT code 2
	address := connectEmissionPair(t, alphaMesh, bravoMesh)
	bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())
	seedContact(t, alphaStore, bravoFingerprint, "accepted")

	if err := alpha.SendMsg(address, "hello"); err != nil {
		t.Fatalf("SendMsg: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		messages, err := alphaStore.Messages(0, 0)
		if err != nil {
			t.Fatalf("alpha messages: %v", err)
		}
		if len(messages) == 1 && messages[0].Status == store.StatusFailed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("alpha messages = %+v, want one failed row", messages)
		}
		time.Sleep(10 * time.Millisecond)
	}
	alpha.retryMu.Lock()
	pendingRetries := len(alpha.retries)
	alpha.retryMu.Unlock()
	if pendingRetries != 0 {
		t.Fatalf("retries after REJECT unknown_sender = %d, want 0", pendingRetries)
	}
}

func TestResendPendingWithoutAcceptedContactSkips(t *testing.T) {
	contactStore := openEmissionStore(t, "contacts.db")
	fake := &fakeStore{pending: []store.Message{{Checksum: "c1", Message: "hello"}}}
	fake.failChanged = true
	conn := newFakeConn()
	service := bareService(conn, fake, nil)
	service.contacts = contactStore
	service.mode = wiringFull
	remote := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 34569}
	contactID := "0123456789abcdef0123456789abcdef"

	// No contact row: replay is skipped, nothing sent, messages stay pending.
	service.resendPending(remote, "bravo", contactID)
	if fake.failCalls != 0 {
		t.Fatalf("fail calls = %d, want 0 (skip, not fail)", fake.failCalls)
	}
	if len(conn.writes) != 0 {
		t.Fatalf("resent %d datagrams without contact row, want 0", len(conn.writes))
	}

	// A non-accepted contact (candidate) is also skipped.
	seedContact(t, contactStore, contactID, store.ContactStateCandidate)
	service.resendPending(remote, "bravo", contactID)
	if len(conn.writes) != 0 {
		t.Fatalf("resent %d datagrams to a candidate contact, want 0", len(conn.writes))
	}

	// An accepted contact replays pending messages.
	valid := validPendingMessage(t)
	fake.pending = []store.Message{valid}
	contact, found, err := contactStore.GetContact(contactID)
	if err != nil || !found {
		t.Fatalf("get contact: found=%v err=%v", found, err)
	}
	contact.State = store.ContactStateAccepted
	if _, err := contactStore.UpdateContact(contact); err != nil {
		t.Fatalf("update contact: %v", err)
	}
	service.resendPending(remote, "bravo", contactID)
	if len(conn.writes) == 0 {
		t.Fatal("accepted contact: no datagram replayed")
	}
}
