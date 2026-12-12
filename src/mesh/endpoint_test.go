package mesh

import (
	"net"
	"testing"
)

func mustNetipAddr(t *testing.T, text string) *net.UDPAddr {
	t.Helper()
	return mustUDPAddr(t, text)
}

func TestEndpointKeyCanonicalRepresentations(t *testing.T) {
	groups := [][]string{
		{"127.0.0.1:9510", "[::ffff:127.0.0.1]:9510"},
		{"[fe80::1%eth0]:9510", "[fe80::1]:9510"},
		{"[2001:db8::1]:9510", "[2001:0db8:0000:0000:0000:0000:0000:0001]:9510"},
	}
	for _, group := range groups {
		want := endpointKey(mustNetipAddr(t, group[0]))
		for _, text := range group[1:] {
			if got := endpointKey(mustNetipAddr(t, text)); got != want {
				t.Fatalf("endpointKey(%s) = %v, want %v (same as %s)", text, got, want, group[0])
			}
		}
	}
	if got := endpointKey(mustNetipAddr(t, "127.0.0.1:9511")); got == endpointKey(mustNetipAddr(t, "127.0.0.1:9510")) {
		t.Fatal("different ports must produce different keys")
	}
}

func TestSetPeerCountAcrossRepresentations(t *testing.T) {
	srv := unitServer(t)
	mapped := mustUDPAddr(t, "[::ffff:127.0.0.1]:9512")
	srv.learnPeer(mapped, "peer", ModeNode, 0, nil)

	srv.setPeerCount(mustUDPAddr(t, "127.0.0.1:9512"), 5)

	infos := srv.PeerInfos()
	if len(infos) != 1 {
		t.Fatalf("PeerInfos = %+v, want 1 peer", infos)
	}
	if infos[0].PeerCount != 5 {
		t.Fatalf("PeerCount = %d, want 5 (set via IPv4 form of IPv6-mapped peer)", infos[0].PeerCount)
	}
}
