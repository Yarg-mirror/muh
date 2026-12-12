package mesh

import (
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

// testIdentity returns a fresh node identity.
func testIdentity(t *testing.T) *identity.Identity {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate identity: %v", err)
	}
	return id
}

func forgedEnvelope(t *testing.T, id *identity.Identity, typ envelope.EnvelopeType, payload []byte) []byte {
	t.Helper()
	env := envelope.New(typ)
	env.Payload = payload
	env.SenderID = [16]byte{0xde, 0xad, 0xbe, 0xef}
	env.RecipientID = [16]byte{0xca, 0xfe}
	env.Flags |= envelope.FlagsSigned
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal %s: %v", typ, err)
	}
	return append(data, id.Sign(data)...)
}

func TestEnvelopeIDsAreEndpointFingerprints(t *testing.T) {
	srv := fakeServer(newFakeConn())
	srv.SetIdentity(testIdentity(t))
	remote := mustUDPAddr(t, "203.0.113.9:54321")

	for _, typ := range []envelope.EnvelopeType{envelope.PING, envelope.GOODBYE} {
		env := envelope.New(typ)
		if _, err := srv.encodeEnvelope(remote, env); err != nil {
			t.Fatalf("encode %s: %v", typ, err)
		}
		wantSender := envelope.Fingerprint("127.0.0.1:34568")
		if env.SenderID != wantSender {
			t.Fatalf("%s sender_id = %x, want fingerprint(local endpoint) %x",
				typ, env.SenderID, wantSender)
		}
		wantRecipient := envelope.Fingerprint(remote.String())
		if env.RecipientID != wantRecipient {
			t.Fatalf("%s recipient_id = %x, want fingerprint(remote) %x",
				typ, env.RecipientID, wantRecipient)
		}
	}
}

func TestHelloWithInformativeIDsLearnsPeer(t *testing.T) {
	srv := fakeServer(newFakeConn())
	srv.SetIdentity(testIdentity(t))
	peerID := testIdentity(t)
	remote := mustUDPAddr(t, "127.0.0.1:9311")

	payload, err := envelope.EncodeHelloObserved(ModeNode, "bob", 0, peerID.PublicKey(), "")
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	srv.handleDatagram(remote, forgedEnvelope(t, peerID, envelope.HELLO, payload))

	srv.mu.RLock()
	learned, found := srv.peers[endpointKey(remote)]
	srv.mu.RUnlock()
	if !found || learned.pubKey == nil {
		t.Fatal("HELLO with arbitrary header IDs not admitted")
	}
}

func TestMessageIDsNotValidated(t *testing.T) {
	srv := fakeServer(newFakeConn())
	srv.SetIdentity(testIdentity(t))
	peerID := testIdentity(t)
	remote := mustUDPAddr(t, "127.0.0.1:9312")
	spy := &messageSpy{}
	srv.SetHooks(spy.hooks())

	hello, err := envelope.EncodeHelloObserved(ModeNode, "bob", 0, peerID.PublicKey(), "")
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	srv.handleDatagram(remote, forgedEnvelope(t, peerID, envelope.HELLO, hello))
	srv.handleDatagram(remote, forgedEnvelope(t, peerID, envelope.MSG, []byte("hi")))

	if spy.msgs != 1 {
		t.Fatalf("MSG with arbitrary header IDs delivered %d times, want 1", spy.msgs)
	}
}

func TestPongSenderIDNotBoundToKey(t *testing.T) {
	srv := fakeServer(newFakeConn())
	srv.SetIdentity(testIdentity(t))
	peerID := testIdentity(t)
	remote := mustUDPAddr(t, "127.0.0.1:9313")
	spy := &messageSpy{}
	srv.SetHooks(spy.hooks())

	hello, err := envelope.EncodeHelloObserved(ModeNode, "bob", 0, peerID.PublicKey(), "")
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	srv.handleDatagram(remote, forgedEnvelope(t, peerID, envelope.HELLO, hello))

	// PONG reaches the liveness path only through its handler; the spy
	// cannot see it, so assert the datagram is accepted by admission.
	pong, err := envelope.EncodePongObserved(time.Now().UTC(), 0, "")
	if err != nil {
		t.Fatalf("encode pong: %v", err)
	}
	data := forgedEnvelope(t, peerID, envelope.PONG, pong)
	if !srv.admitDatagram(remote, mustDecode(t, data), data, decodedBodies{}) {
		t.Fatal("PONG with arbitrary sender_id not admitted")
	}
}

func mustDecode(t *testing.T, data []byte) *envelope.Envelope {
	t.Helper()
	env, err := decodeEnvelope(data)
	if err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	return env
}

func TestGoodbyeWithInformativeIDsDropsPeer(t *testing.T) {
	srv := fakeServer(newFakeConn())
	srv.SetIdentity(testIdentity(t))
	peerID := testIdentity(t)
	remote := mustUDPAddr(t, "127.0.0.1:9314")

	hello, err := envelope.EncodeHelloObserved(ModeNode, "bob", 0, peerID.PublicKey(), "")
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	srv.handleDatagram(remote, forgedEnvelope(t, peerID, envelope.HELLO, hello))

	goodbye := envelope.EncodeGoodbye(time.Now().UTC())
	srv.handleDatagram(remote, forgedEnvelope(t, peerID, envelope.GOODBYE, goodbye))
	srv.mu.RLock()
	_, stillKnown := srv.peers[endpointKey(remote)]
	srv.mu.RUnlock()
	if stillKnown {
		t.Fatal("GOODBYE with arbitrary header IDs did not drop the peer")
	}
}
