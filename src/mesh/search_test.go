package mesh

import (
	"crypto/ed25519"
	"encoding/hex"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

func keyFingerprint(t *testing.T, publicKey ed25519.PublicKey) [16]byte {
	t.Helper()
	return identity.FingerprintOf(publicKey)
}

func fingerprintText(fingerprint [16]byte) string {
	return hex.EncodeToString(fingerprint[:])
}

func TestSearchPeerAnswersKnownEndpoint(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	keyID := testIdentity(t)
	bob := mustUDPAddr(t, "127.0.0.1:9602")
	srv.learnPeer(bob, "bob", ModeNode, 0, keyID.PublicKey())
	fingerprint := keyFingerprint(t, keyID.PublicKey())

	remote := mustUDPAddr(t, "127.0.0.1:9601")
	insertPeer(t, srv, remote.String(), &peer{connected: true, name: "requester"})
	srv.handleDatagram(remote, buildPacket(t, envelope.SEARCH_PEER,
		envelope.EncodeSearchPeer(fingerprint), remote))

	writes := fc.writtenEnvelopes(t)
	if len(writes) != 1 || writes[0].Type != envelope.SEARCH_PEER_ACK {
		t.Fatalf("writes = %v, want [SEARCH_PEER_ACK]", envelopeTypes(writes))
	}
	gotFingerprint, endpoint, err := envelope.DecodeSearchPeerAck(writes[0].Payload)
	if err != nil || gotFingerprint != fingerprint || endpoint != bob.String() {
		t.Fatalf("ack = %x %q err=%v, want %x %s",
			gotFingerprint, endpoint, err, fingerprint, bob.String())
	}
}

func TestSearchPeerAnswersUnknown(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "127.0.0.1:9604")
	insertPeer(t, srv, remote.String(), &peer{connected: true, name: "requester"})
	var fingerprint [16]byte
	copy(fingerprint[:], "missing-key-0001")
	srv.handleDatagram(remote, buildPacket(t, envelope.SEARCH_PEER,
		envelope.EncodeSearchPeer(fingerprint), remote))

	writes := fc.writtenEnvelopes(t)
	if len(writes) != 1 || writes[0].Type != envelope.SEARCH_PEER_ACK {
		t.Fatalf("writes = %v, want [SEARCH_PEER_ACK]", envelopeTypes(writes))
	}
	if _, endpoint, err := envelope.DecodeSearchPeerAck(writes[0].Payload); err != nil || endpoint != "" {
		t.Fatalf("unknown ack endpoint = %q err=%v, want empty", endpoint, err)
	}
}

func TestSearchPeerAckSendsHelloToHint(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	serverIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate server identity: %v", err)
	}
	srv.SetIdentity(serverIdentity)
	var fingerprint [16]byte
	copy(fingerprint[:], "hinted-key-00001")
	payload, err := envelope.EncodeSearchPeerAck(fingerprint, "127.0.0.1:9605")
	if err != nil {
		t.Fatalf("encode ack: %v", err)
	}
	remote := mustUDPAddr(t, "127.0.0.1:9606")
	env := envelope.New(envelope.SEARCH_PEER_ACK)
	env.Payload = payload
	srv.handleSearchPeerAck(remote, env)

	writes := fc.writtenEnvelopes(t)
	if len(writes) != 1 || writes[0].Type != envelope.HELLO {
		t.Fatalf("writes = %v, want [HELLO] to the hinted endpoint", envelopeTypes(writes))
	}
}

func TestSearchFingerprintAsksTopPeersAndDeduplicates(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	for i, count := range []int{9, 7, 5, 3} {
		addr := mustUDPAddr(t, "127.0.0.1:97"+string(rune('0'+i)))
		insertPeer(t, srv, addr.String(), &peer{connected: true, peerCount: count})
	}
	var fingerprint [16]byte
	copy(fingerprint[:], "searched-key-001")

	srv.SearchFingerprint(fingerprintText(fingerprint))
	if writes := fc.writtenEnvelopes(t); len(writes) != 3 {
		t.Fatalf("first batch writes = %v, want 3 SEARCH_PEER", envelopeTypes(writes))
	}
	srv.SearchFingerprint(fingerprintText(fingerprint))
	if writes := fc.writtenEnvelopes(t); len(writes) != 3 {
		t.Fatalf("dedup writes = %d, want still 3", len(writes))
	}
}
