package messaging

import (
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func generatedPublicKey(t *testing.T) ed25519.PublicKey {
	t.Helper()
	nodeIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate identity: %v", err)
	}
	return nodeIdentity.PublicKey()
}

func openMessageStore(t *testing.T, name string) (*store.Store, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), name+".db")
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open %s store: %v", name, err)
	}
	t.Cleanup(func() { messageStore.Close() })
	return messageStore, dbPath
}

func seedMessageContact(t *testing.T, messageStore *store.Store,
	publicKey ed25519.PublicKey, state store.ContactState,
) string {
	t.Helper()
	contactID := mesh.FingerprintHex(publicKey)
	_, err := messageStore.UpsertContact(store.Contact{
		ID:     contactID,
		Pubkey: base64.StdEncoding.EncodeToString(publicKey),
		State:  state,
	})
	if err != nil {
		t.Fatalf("seed %s contact: %v", state, err)
	}
	return contactID
}

func keyEnvelope(t *testing.T, publicKey ed25519.PublicKey,
	text string,
) (*envelope.Envelope, []byte) {
	t.Helper()
	env := envelope.New(envelope.MSG)
	env.Payload = []byte(text)
	env.SenderID = identity.FingerprintOf(publicKey)
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal message: %v", err)
	}
	return env, raw
}

func admissionService(t *testing.T, messageStore *store.Store) (*fakeConn, *Service) {
	t.Helper()
	fc := newFakeConn()
	service := bareService(fc, messageStore, nil)
	service.contacts = messageStore
	service.mode = wiringFull
	return fc, service
}

func countMessageRows(t *testing.T, dbPath, senderID string) int {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer db.Close()
	var count int
	const query = "SELECT COUNT(*) FROM message WHERE sender_id = ?"
	if err := db.QueryRow(query, senderID).Scan(&count); err != nil {
		t.Fatalf("count message rows: %v", err)
	}
	return count
}

func countLimboRows(t *testing.T, dbPath, senderID string) int {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer db.Close()
	var count int
	const query = "SELECT COUNT(*) FROM message WHERE status = 'quarantined' AND sender_id = ?"
	if err := db.QueryRow(query, senderID).Scan(&count); err != nil {
		t.Fatalf("count limbo rows: %v", err)
	}
	return count
}

func countAcks(envs []*envelope.Envelope) int {
	count := 0
	for _, env := range envs {
		if env.Type == envelope.MSG_ACK {
			count++
		}
	}
	return count
}

func TestCandidateSenderMessageIsQuarantined(t *testing.T) {
	messageStore, dbPath := openMessageStore(t, "bob")
	publicKey := generatedPublicKey(t)
	contactID := seedMessageContact(t, messageStore, publicKey,
		store.ContactStateCandidate)
	fc, service := admissionService(t, messageStore)
	remote := mustUDPAddr(t, "127.0.0.1:9811")

	env, raw := keyEnvelope(t, publicKey, "hello")
	service.handleMsg(remote, env, raw, mesh.DispatchContext{SenderName: "peer"})

	messages, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("candidate message visible in chat: %+v", messages)
	}
	if got := countMessageRows(t, dbPath, contactID); got != 1 {
		t.Fatalf("stored rows = %d, want 1 quarantined row", got)
	}
	if got := countAcks(fc.writtenEnvelopes(t)); got != 1 {
		t.Fatalf("acks = %d, want 1 for a stored quarantined message", got)
	}
}

func TestAcceptedSenderMessageIsVisible(t *testing.T) {
	messageStore, dbPath := openMessageStore(t, "bob")
	publicKey := generatedPublicKey(t)
	contactID := seedMessageContact(t, messageStore, publicKey,
		store.ContactStateAccepted)
	fc, service := admissionService(t, messageStore)
	remote := mustUDPAddr(t, "127.0.0.1:9812")

	env, raw := keyEnvelope(t, publicKey, "hello")
	service.handleMsg(remote, env, raw, mesh.DispatchContext{SenderName: "peer"})

	messages, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 1 || messages[0].Message != "hello" {
		t.Fatalf("messages = %+v, want the accepted message", messages)
	}
	if got := countMessageRows(t, dbPath, contactID); got != 1 {
		t.Fatalf("stored rows = %d, want 1", got)
	}
	if got := countAcks(fc.writtenEnvelopes(t)); got != 1 {
		t.Fatalf("acks = %d, want 1", got)
	}
}

func TestLimboCapDropsFourthMessageWithoutAck(t *testing.T) {
	messageStore, dbPath := openMessageStore(t, "bob")
	publicKey := generatedPublicKey(t)
	contactID := seedMessageContact(t, messageStore, publicKey,
		store.ContactStateCandidate)
	fc, service := admissionService(t, messageStore)
	remote := mustUDPAddr(t, "127.0.0.1:9813")

	for index := range 4 {
		env, raw := keyEnvelope(t, publicKey, fmt.Sprintf("m%d", index))
		service.handleMsg(remote, env, raw, mesh.DispatchContext{SenderName: "peer"})
	}

	if got := countAcks(fc.writtenEnvelopes(t)); got != 3 {
		t.Fatalf("acks = %d, want 3: the fourth message must be dropped", got)
	}
	if got := countMessageRows(t, dbPath, contactID); got != 3 {
		t.Fatalf("stored rows = %d, want 3 quarantined rows", got)
	}
}

func TestAcceptedSenderIsNotCapped(t *testing.T) {
	messageStore, dbPath := openMessageStore(t, "bob")
	publicKey := generatedPublicKey(t)
	contactID := seedMessageContact(t, messageStore, publicKey,
		store.ContactStateAccepted)
	fc, service := admissionService(t, messageStore)
	remote := mustUDPAddr(t, "127.0.0.1:9814")

	for index := range 4 {
		env, raw := keyEnvelope(t, publicKey, fmt.Sprintf("a%d", index))
		service.handleMsg(remote, env, raw, mesh.DispatchContext{SenderName: "peer"})
	}

	if got := countAcks(fc.writtenEnvelopes(t)); got != 4 {
		t.Fatalf("acks = %d, want 4", got)
	}
	if got := countMessageRows(t, dbPath, contactID); got != 4 {
		t.Fatalf("stored rows = %d, want 4", got)
	}
}

func TestRefuseContactPurgesLimboMessages(t *testing.T) {
	messageStore, dbPath := openMessageStore(t, "bob")
	publicKey := generatedPublicKey(t)
	contactID := seedMessageContact(t, messageStore, publicKey,
		store.ContactStateIncoming)
	_, service := admissionService(t, messageStore)
	remote := mustUDPAddr(t, "127.0.0.1:9815")

	env, raw := keyEnvelope(t, publicKey, "hello")
	service.handleMsg(remote, env, raw, mesh.DispatchContext{SenderName: "peer"})
	if got := countMessageRows(t, dbPath, contactID); got != 1 {
		t.Fatalf("stored rows = %d, want 1 before refusal", got)
	}

	if err := service.RefuseContact(contactID); err != nil {
		t.Fatalf("refuse contact: %v", err)
	}
	contact, found, err := messageStore.GetContact(contactID)
	if err != nil || !found || contact.State != store.ContactStateRefused {
		t.Fatalf("contact after refusal: %+v found=%v err=%v, want persisted refused",
			contact, found, err)
	}
	if got := countMessageRows(t, dbPath, contactID); got != 0 {
		t.Fatalf("stored rows = %d, want purge", got)
	}
}

func TestFirstMessageFromStrangerCreatesIncomingContact(t *testing.T) {
	messageStore, dbPath := openMessageStore(t, "bob")
	meshSrv := startNode(t, "bob")
	setNodeIdentity(t, meshSrv)
	New(meshSrv, messageStore, messageStore)
	go meshSrv.Serve()
	peer := handshakePeer(t, meshSrv, "alice", 0)
	waitPeerInfo(t, meshSrv, "alice")
	contactID := mesh.FingerprintHex(peer.id.PublicKey())

	peer.write(t, &envelope.Envelope{Type: envelope.MSG, Payload: []byte("hello")})

	waitContactState(t, messageStore, contactID, store.ContactStateIncoming)
	messages, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("stranger message visible in chat: %+v", messages)
	}
	if got := countMessageRows(t, dbPath, contactID); got != 1 {
		t.Fatalf("stored rows = %d, want 1 quarantined row", got)
	}
}

func TestAcceptContactRevealsQuarantinedMessages(t *testing.T) {
	messageStore, dbPath := openMessageStore(t, "bob")
	publicKey := generatedPublicKey(t)
	contactID := seedMessageContact(t, messageStore, publicKey,
		store.ContactStateIncoming)
	_, service := admissionService(t, messageStore)
	remote := mustUDPAddr(t, "127.0.0.1:9816")

	env, raw := keyEnvelope(t, publicKey, "hello")
	service.handleMsg(remote, env, raw, mesh.DispatchContext{SenderName: "peer"})
	if got := countLimboRows(t, dbPath, contactID); got != 1 {
		t.Fatalf("limbo rows before accept = %d, want 1", got)
	}
	messages, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages before accept: %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("messages before accept = %+v, want none", messages)
	}

	if err := service.AcceptContact(contactID); err != nil {
		t.Fatalf("accept contact: %v", err)
	}
	if got := countLimboRows(t, dbPath, contactID); got != 0 {
		t.Fatalf("limbo rows after accept = %d, want 0", got)
	}
	messages, err = messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages after accept: %v", err)
	}
	if len(messages) != 1 || messages[0].Message != "hello" {
		t.Fatalf("messages after accept = %+v, want the revealed message", messages)
	}
}
