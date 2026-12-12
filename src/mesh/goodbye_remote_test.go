package mesh_test

import (
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/mesh"
)

func TestShutdownGoodbyeRemovesPeerOnRemote(t *testing.T) {
	alice, err := mesh.New(0, "alice", mesh.ModeNode)
	if err != nil {
		t.Fatalf("New alice: %v", err)
	}
	defer alice.Close()
	bob, err := mesh.New(0, "bob", mesh.ModeNode)
	if err != nil {
		t.Fatalf("New bob: %v", err)
	}
	defer bob.Close()
	go alice.Serve()
	go bob.Serve()

	if err := bob.Connect(serverAddress(alice)); err != nil {
		t.Fatalf("bob.Connect(alice): %v", err)
	}
	waitPeerInfo(t, alice, "bob", mesh.ModeNode)
	waitPeerInfo(t, bob, "alice", mesh.ModeNode)

	if err := alice.Close(); err != nil {
		t.Fatalf("alice.Close: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if peers := bob.PeerInfos(); len(peers) == 0 {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("bob still lists alice after her goodbye: %+v", peers)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
