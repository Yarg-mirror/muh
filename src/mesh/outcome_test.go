package mesh

import (
	"strconv"
	"testing"
)

func TestUpsertPeerOutcomeAddedThenUnchangedUpdated(t *testing.T) {
	srv := unitServer(t)
	addr := mustUDPAddr(t, "127.0.0.1:9510")

	first := srv.upsertPeer(addr, "peer", ModeNode, 0, nil)
	if first.outcome != peerOutcomeAdded {
		t.Fatalf("first outcome = %v, want Added", first.outcome)
	}
	if first.changed == nil {
		t.Fatal("first changed = nil, want published PeerInfo")
	}

	second := srv.upsertPeer(addr, "peer", ModeNode, 0, nil)
	if second.outcome != peerOutcomeUpdated {
		t.Fatalf("second outcome = %v, want Updated", second.outcome)
	}
	if second.changed != nil {
		t.Fatalf("second changed = %+v, want nil (unchanged)", second.changed)
	}
}

func TestUpsertPeerOutcomeRejectedFullAtCapacity(t *testing.T) {
	srv := unitServer(t)
	for range maxPeers {
		port := 9600 + len(srv.peers)
		insertPeer(t, srv, "127.0.0.1:"+strconv.Itoa(port), &peer{name: "seed"})
	}

	update := srv.upsertPeer(mustUDPAddr(t, "127.0.0.1:9799"), "new", ModeNode, 0, nil)
	if update.outcome != peerOutcomeRejectedFull {
		t.Fatalf("outcome = %v, want RejectedFull", update.outcome)
	}
	if got := len(srv.peers); got != maxPeers {
		t.Fatalf("peers = %d, want %d (untouched)", got, maxPeers)
	}
}

func TestUpsertPeerOutcomeRejectedKeyKeepsStoredPeer(t *testing.T) {
	srv := unitServer(t)
	addr := mustUDPAddr(t, "127.0.0.1:9520")
	firstKey := newIdentityBundle(t)
	otherKey := newIdentityBundle(t)

	learned := srv.upsertPeer(addr, "first", ModeNode, 0, firstKey.publicKey)
	if learned.outcome != peerOutcomeAdded {
		t.Fatalf("learn outcome = %v, want Added", learned.outcome)
	}
	rejected := srv.upsertPeer(addr, "second", ModeNode, 0, otherKey.publicKey)
	if rejected.outcome != peerOutcomeRejectedKey {
		t.Fatalf("outcome = %v, want RejectedKey (TOFU)", rejected.outcome)
	}
	snapshot, found := srv.PeerSnapshotByAddr(addr)
	if !found || snapshot.Name != "first" {
		t.Fatalf("stored peer = %+v found=%v, want name first untouched", snapshot, found)
	}
}
