package server_test

import (
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/server"
)

func TestShutdownGoodbyeRemovesPeerOnRemote(t *testing.T) {
	alice, err := server.New(0, nil, "alice", server.ModeNode)
	if err != nil {
		t.Fatalf("New alice: %v", err)
	}
	defer alice.Close()
	bob, err := server.New(0, nil, "bob", server.ModeNode)
	if err != nil {
		t.Fatalf("New bob: %v", err)
	}
	defer bob.Close()
	go alice.Serve()
	go bob.Serve()

	if err := bob.Connect(serverAddress(alice)); err != nil {
		t.Fatalf("bob.Connect(alice): %v", err)
	}
	waitPeerInfo(t, alice, "bob", server.ModeNode)
	waitPeerInfo(t, bob, "alice", server.ModeNode)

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
