package mesh

import (
	"net"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

// peerEventSpy counts lifecycle hooks.
type peerEventSpy struct {
	learned int
	lost    int
}

func (s *peerEventSpy) hooks() Hooks {
	return Hooks{
		OnPeerLearned: func(_ *net.UDPAddr, _, _ string) { s.learned++ },
		OnPeerLost:    func(_ *net.UDPAddr) { s.lost++ },
	}
}

func helloPacket(t *testing.T, remote string, id *identity.Identity) (string, []byte) {
	t.Helper()
	payload, err := envelope.EncodeHelloObserved(ModeNode, "bob", 0, id.PublicKey(), "")
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	addr := mustUDPAddr(t, remote)
	return addr.String(), forgedEnvelope(t, id, envelope.HELLO, payload)
}

func TestPeerLearnedHookFiresOnAcceptedHello(t *testing.T) {
	srv := fakeServer(newFakeConn())
	srv.SetIdentity(testIdentity(t))
	spy := &peerEventSpy{}
	srv.SetHooks(spy.hooks())

	peerID := testIdentity(t)
	remote, data := helloPacket(t, "127.0.0.1:9501", peerID)
	srv.handleDatagram(mustUDPAddr(t, remote), data)

	if spy.learned != 1 {
		t.Fatalf("learned hook fired %d times, want 1", spy.learned)
	}
}

func TestPeerLostHookFiresOnGoodbye(t *testing.T) {
	srv := fakeServer(newFakeConn())
	srv.SetIdentity(testIdentity(t))
	spy := &peerEventSpy{}
	srv.SetHooks(spy.hooks())

	peerID := testIdentity(t)
	remoteText, hello := helloPacket(t, "127.0.0.1:9502", peerID)
	remote := mustUDPAddr(t, remoteText)
	srv.handleDatagram(remote, hello)

	goodbye := forgedEnvelope(t, peerID, envelope.GOODBYE, envelope.EncodeGoodbye(time.Now().UTC()))
	srv.handleDatagram(remote, goodbye)

	if spy.lost != 1 {
		t.Fatalf("lost hook fired %d times, want 1", spy.lost)
	}
}

func TestPeerLostHookFiresOnExpiry(t *testing.T) {
	srv := unitServer(t)
	spy := &peerEventSpy{}
	srv.SetHooks(spy.hooks())

	now := time.Now()
	addr := mustUDPAddr(t, "127.0.0.1:9503")
	insertPeer(t, srv, addr.String(), &peer{
		connected:    true,
		lastActivity: now.Add(-time.Hour),
	})

	srv.checkPeers(now, time.Second)
	if spy.lost != 1 {
		t.Fatalf("expiry lost hook fired %d times, want 1", spy.lost)
	}
}
