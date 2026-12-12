package messaging

import (
	"crypto/ed25519"
	"net"
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func TestAddressSeqUnknownKeyIsZeroAndDoesNotConsume(t *testing.T) {
	service := bareService(newFakeConn(), &fakeStore{}, &fakeSink{})
	addr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9999}

	unknown := mesh.PeerSnapshot{Addr: addr}
	for range 2 {
		env := service.buildAddressMessage(unknown, addr.String(), "hello")
		if env.Seq != 0 {
			t.Fatalf("unknown-key seq = %d, want 0 (no sequence until key learned)", env.Seq)
		}
	}

	known := mesh.PeerSnapshot{Addr: addr, PubKey: ed25519.PublicKey(make([]byte, ed25519.PublicKeySize))}
	env := service.buildAddressMessage(known, addr.String(), "hello")
	if env.Seq != 1 {
		t.Fatalf("first known-key seq = %d, want 1 (unknown-key sends consumed nothing)", env.Seq)
	}
}

func TestNewSeedsSeqCountersFromStore(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "seed.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()

	ownIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate identity: %v", err)
	}
	peerIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate peer identity: %v", err)
	}
	peerFingerprint := peerIdentity.ID()

	env := envelope.New(envelope.MSG)
	env.Payload = []byte("before restart")
	env.Seq = 41
	env.SenderID = ownIdentity.ID()
	env.RecipientID = peerFingerprint
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, _, err := messageStore.Record("alpha", "bravo", "before restart", env.Checksum.Hex(), "", raw); err != nil {
		t.Fatalf("record: %v", err)
	}

	meshSrv, err := mesh.New(0, "alpha", mesh.ModeNode)
	if err != nil {
		t.Fatalf("new mesh: %v", err)
	}
	defer meshSrv.Close()
	meshSrv.SetIdentity(ownIdentity)
	restarted := New(meshSrv, messageStore, messageStore)

	peerHex := mesh.FingerprintHex(peerIdentity.PublicKey())
	if got := restarted.nextSeq(peerHex); got != 42 {
		t.Fatalf("nextSeq after restart = %d, want 42 (seeded from stored max 41)", got)
	}
	if got := restarted.nextSeq("00112233445566778899aabbccddeeff"); got != 1 {
		t.Fatalf("nextSeq for new recipient = %d, want 1", got)
	}
}
