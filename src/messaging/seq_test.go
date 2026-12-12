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

func TestSendMsgAssignsIncrementingSeqPerRecipient(t *testing.T) {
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
	seedContact(t, alphaStore, mesh.FingerprintHex(bravoMesh.OwnPublicKey()), "accepted")
	seedContact(t, bravoStore, mesh.FingerprintHex(alphaMesh.OwnPublicKey()), "accepted")

	for _, text := range []string{"first", "second"} {
		if err := alpha.SendMsg(addr, text); err != nil {
			t.Fatalf("SendMsg(%q): %v", text, err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs, err := bravoStore.Messages(0, 0)
		if err != nil {
			t.Fatalf("messages: %v", err)
		}
		if len(msgs) == 2 && msgs[0].Seq == 1 && msgs[1].Seq == 2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("seqs = %+v, want 1 then 2", msgs)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
