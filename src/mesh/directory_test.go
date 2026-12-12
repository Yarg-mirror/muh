package mesh

import (
	"testing"
)

func learnKeyAt(t *testing.T, srv *Server, address string, id *identityBundle) {
	t.Helper()
	addr := mustUDPAddr(t, address)
	srv.learnPeer(addr, "peer", ModeNode, 0, id.publicKey)
}

// identityBundle is a generated key usable at several endpoints.
type identityBundle struct {
	publicKey   []byte
	fingerprint string
}

func newIdentityBundle(t *testing.T) *identityBundle {
	t.Helper()
	id := testIdentity(t)
	publicKey := id.PublicKey()
	return &identityBundle{
		publicKey:   publicKey,
		fingerprint: FingerprintHex(publicKey),
	}
}

func TestDirectoryLastLearnedEndpointWins(t *testing.T) {
	srv := unitServer(t)
	id := newIdentityBundle(t)

	learnKeyAt(t, srv, "127.0.0.1:7001", id)
	learnKeyAt(t, srv, "127.0.0.1:7002", id)

	remote, found := srv.RemoteByFingerprint(id.fingerprint)
	if !found || remote.Port != 7002 {
		t.Fatalf("RemoteByFingerprint = %v found=%v, want port 7002", remote, found)
	}
}

func TestDirectoryRemovalDropsOnlyMappedEndpoint(t *testing.T) {
	srv := unitServer(t)
	id := newIdentityBundle(t)
	learnKeyAt(t, srv, "127.0.0.1:7001", id)
	learnKeyAt(t, srv, "127.0.0.1:7002", id)

	// Dropping the older endpoint keeps the mapping on the newest one.
	srv.dropPeer(mustUDPAddr(t, "127.0.0.1:7001"), "test")
	remote, found := srv.RemoteByFingerprint(id.fingerprint)
	if !found || remote.Port != 7002 {
		t.Fatalf("after old drop: remote=%v found=%v, want port 7002", remote, found)
	}

	// Dropping the mapped endpoint clears the entry: no fallback.
	srv.dropPeer(mustUDPAddr(t, "127.0.0.1:7002"), "test")
	if _, found := srv.RemoteByFingerprint(id.fingerprint); found {
		t.Fatal("directory still resolves a dropped endpoint")
	}
}

func TestDirectoryUnknownFingerprint(t *testing.T) {
	srv := unitServer(t)
	if _, found := srv.RemoteByFingerprint("00112233445566778899aabbccddeeff"); found {
		t.Fatal("unknown fingerprint resolved")
	}
}
