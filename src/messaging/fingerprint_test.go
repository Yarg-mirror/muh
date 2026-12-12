package messaging

import (
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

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

	bravoFingerprint := mesh.FingerprintHex(bravoMesh.OwnPublicKey())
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
