package messaging

import (
	"encoding/hex"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func waitPeerName(t *testing.T, meshSrv *mesh.Server, name string) {
	t.Helper()
	waitPeerInfo(t, meshSrv, name)
}

func waitStoredMessage(t *testing.T, messageStore *store.Store, text string) store.Message {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs, err := messageStore.Messages(0, 0)
		if err != nil {
			t.Fatalf("Messages failed: %v", err)
		}
		for _, msg := range msgs {
			if msg.Message == text {
				return msg
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("message %q not stored", text)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitDelivered(t *testing.T, messageStore *store.Store, checksum string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs, err := messageStore.Messages(0, 0)
		if err != nil {
			t.Fatalf("Messages failed: %v", err)
		}
		for _, msg := range msgs {
			if msg.Checksum == checksum && msg.Status == store.StatusDelivered {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("message %q not delivered", checksum)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestHandshakeResendsPendingMessage verifies the OnHandshake hook: an
// undelivered message stored before the handshake is replayed once the
// peer is known, then acknowledged.
func TestHandshakeResendsPendingMessage(t *testing.T) {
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
	port := bravoMesh.Conn.LocalAddr().(*net.UDPAddr).Port
	bravoAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	const text = "resend me"
	bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())
	fingerprintBytes, err := hex.DecodeString(bravoFingerprint)
	if err != nil {
		t.Fatalf("decode bravo fingerprint: %v", err)
	}
	env := envelope.New(envelope.MSG)
	env.Payload = []byte(text)
	copy(env.RecipientID[:], fingerprintBytes)
	parsed, err := net.ResolveUDPAddr("udp", bravoAddr)
	if err != nil {
		t.Fatalf("resolve bravo: %v", err)
	}
	seedContact(t, alphaStore, bravoFingerprint, "accepted")
	seedContact(t, bravoStore, mesh.FingerprintHex(alphaMesh.OwnPublicKey()), "accepted")
	raw, err := alphaMesh.EncodeEnvelope(parsed, env)
	if err != nil {
		t.Fatalf("encode pending message: %v", err)
	}
	if _, _, err := alphaStore.Record("alpha", "bravo", text, env.Checksum.Hex(), "", raw); err != nil {
		t.Fatalf("store pending message: %v", err)
	}

	go alphaMesh.Serve()
	go bravoMesh.Serve()
	if err := alphaMesh.Connect(bravoAddr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	waitPeerName(t, bravoMesh, "alpha")
	stored := waitStoredMessage(t, bravoStore, text)
	waitDelivered(t, alphaStore, stored.Checksum)
}

// TestHandshakeRevivesFailedMessage verifies that a message whose
// retries were exhausted (status failed) is revived and replayed
// when its recipient handshakes again, then acknowledged.
func TestHandshakeRevivesFailedMessage(t *testing.T) {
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
	port := bravoMesh.Conn.LocalAddr().(*net.UDPAddr).Port
	bravoAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	const text = "revive me"
	bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())
	fingerprintBytes, err := hex.DecodeString(bravoFingerprint)
	if err != nil {
		t.Fatalf("decode bravo fingerprint: %v", err)
	}
	env := envelope.New(envelope.MSG)
	env.Payload = []byte(text)
	copy(env.RecipientID[:], fingerprintBytes)
	parsed, err := net.ResolveUDPAddr("udp", bravoAddr)
	if err != nil {
		t.Fatalf("resolve bravo: %v", err)
	}
	seedContact(t, alphaStore, bravoFingerprint, "accepted")
	seedContact(t, bravoStore, mesh.FingerprintHex(alphaMesh.OwnPublicKey()), "accepted")
	raw, err := alphaMesh.EncodeEnvelope(parsed, env)
	if err != nil {
		t.Fatalf("encode failed message: %v", err)
	}
	if _, _, err := alphaStore.Record("alpha", "bravo", text, env.Checksum.Hex(), "", raw); err != nil {
		t.Fatalf("store failed message: %v", err)
	}
	if _, err := alphaStore.Fail(env.Checksum.Hex()); err != nil {
		t.Fatalf("exhaust retries: %v", err)
	}

	go alphaMesh.Serve()
	go bravoMesh.Serve()
	if err := alphaMesh.Connect(bravoAddr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	waitPeerName(t, bravoMesh, "alpha")
	stored := waitStoredMessage(t, bravoStore, text)
	waitDelivered(t, alphaStore, stored.Checksum)
}
