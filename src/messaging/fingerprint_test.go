package messaging

import (
	"bytes"
	"crypto/ed25519"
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

func TestSendByFingerprintStoresKeyIDs(t *testing.T) {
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

	alphaMesh, alpha := newServiceNode(t, "alpha", alphaStore)
	bravoMesh, _ := newServiceNode(t, "bravo", bravoStore)
	go alphaMesh.Serve()
	go bravoMesh.Serve()
	port := bravoMesh.Conn.LocalAddr().(*net.UDPAddr).Port
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if err := alphaMesh.Connect(addr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	waitPeerInfo(t, alphaMesh, "bravo")
	seedContact(t, bravoStore, mesh.FingerprintHex(alphaMesh.OwnPublicKey()), "accepted")

	bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())
	seedContact(t, alphaStore, bravoFingerprint, "accepted")
	if err := alpha.SendMsg(bravoFingerprint, "by fingerprint"); err != nil {
		t.Fatalf("SendMsg(fingerprint): %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs, err := bravoStore.Messages(0, 0)
		if err != nil {
			t.Fatalf("messages: %v", err)
		}
		if len(msgs) == 1 {
			if msgs[0].RecipientID != bravoFingerprint {
				t.Fatalf("recipient_id = %q, want %q", msgs[0].RecipientID, bravoFingerprint)
			}
			wantSender := mesh.FingerprintHex(alphaMesh.OwnPublicKey())
			if msgs[0].SenderID != wantSender {
				t.Fatalf("sender_id = %q, want %q", msgs[0].SenderID, wantSender)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("message not stored")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSendToUnknownFingerprintStoresFailedRow(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "unknown.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()
	_, service := newServiceNode(t, "alpha", messageStore)

	const unknown = "00112233445566778899aabbccddeeff"
	if err := service.SendMsg(unknown, "nowhere"); !errors.Is(err, ErrContactNotFound) {
		t.Fatalf("SendMsg unknown = %v, want ErrContactNotFound", err)
	}
	msgs, err := messageStore.Messages(0, 0)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("messages = %v err=%v, want one failed row", msgs, err)
	}
	if msgs[0].Status != store.StatusFailed || msgs[0].RecipientID != unknown {
		t.Fatalf("failed row = %+v, want failed with recipient_id %s", msgs[0], unknown)
	}
}

// TestSendByFingerprintOfflineRecordsQueued covers an accepted
// contact absent from the mesh directory: the send records a
// failed row for revival and reports ErrRecordedOffline, which
// the web layer maps to a queued response instead of an error.
func TestSendByFingerprintOfflineRecordsQueued(t *testing.T) {
	alphaStore, err := store.Open(filepath.Join(t.TempDir(), "alpha.db"))
	if err != nil {
		t.Fatalf("open alpha store: %v", err)
	}
	defer alphaStore.Close()
	alphaMesh, alpha := newServiceNode(t, "alpha", alphaStore)
	go alphaMesh.Serve()
	defer alphaMesh.Close()

	bravoFingerprint := identity.FingerprintOf(
		ed25519.PublicKey(bytes.Repeat([]byte{9}, ed25519.PublicKeySize)))
	seedContact(t, alphaStore, bravoFingerprint.Hex(), "accepted")

	err = alpha.SendMsg(bravoFingerprint.Hex(), "queued while offline")
	if !errors.Is(err, ErrRecordedOffline) {
		t.Fatalf("SendMsg offline = %v, want ErrRecordedOffline", err)
	}
	msgs, err := alphaStore.Messages(0, 0)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("messages = %v err=%v, want one failed row", msgs, err)
	}
	if msgs[0].Status != store.StatusFailed ||
		msgs[0].RecipientID != bravoFingerprint.Hex() {
		t.Fatalf("queued row = %+v, want failed for offline contact", msgs[0])
	}
}
