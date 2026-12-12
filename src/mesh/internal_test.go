package mesh

import (
	"net"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
)

func TestSortSharedPeersOrderAndCap(t *testing.T) {
	a := mustUDPAddr(t, "127.0.0.1:8001")
	b := mustUDPAddr(t, "127.0.0.1:8002")
	c := mustUDPAddr(t, "127.0.0.1:8003")
	entries := []sharedPeerEntry{{addr: c, count: 1}, {addr: b, count: 3}, {addr: a, count: 3}}
	desc := sortSharedPeers(append([]sharedPeerEntry(nil), entries...), false)
	if len(desc) != 3 || desc[0] != a || desc[1] != b || desc[2] != c {
		t.Fatalf("desc = %v, want [a b c] (count desc, addr tiebreak)", desc)
	}
	asc := sortSharedPeers(append([]sharedPeerEntry(nil), entries...), true)
	if len(asc) != 3 || asc[0] != c || asc[1] != a || asc[2] != b {
		t.Fatalf("asc = %v, want [c a b]", asc)
	}
	many := make([]sharedPeerEntry, 60)
	for i := range many {
		many[i] = sharedPeerEntry{
			addr:  mustUDPAddr(t, "127.0.0.1:81"+string(rune('0'+i%10))+string(rune('0'+i/10))),
			count: i,
		}
	}
	if got := sortSharedPeers(many, false); len(got) != envelope.MaxSharedPeers {
		t.Fatalf("capped len = %d, want %d", len(got), envelope.MaxSharedPeers)
	}
}

func TestPingRecipientFallback(t *testing.T) {
	if got := pingRecipient(endpointKey(mustUDPAddr(t, "1.1.1.1:1")), &peer{name: "bob"}); got != "bob" {
		t.Fatalf("named recipient = %q, want bob", got)
	}
	if got := pingRecipient(endpointKey(mustUDPAddr(t, "1.1.1.1:1")), &peer{}); got != "1.1.1.1:1" {
		t.Fatalf("anonymous recipient = %q, want key fallback", got)
	}
}

func TestIsSelfBranches(t *testing.T) {
	fc := newFakeConn() // local 127.0.0.1:34568 (specified)
	srv := fakeServer(fc)
	if !srv.isSelf(mustUDPAddr(t, "127.0.0.1:34568")) {
		t.Fatal("specified loopback same endpoint: isSelf = false, want true")
	}
	if srv.isSelf(mustUDPAddr(t, "127.0.0.2:34568")) {
		t.Fatal("specified loopback different IP: isSelf = true, want false")
	}
	if srv.isSelf(mustUDPAddr(t, "127.0.0.1:9999")) {
		t.Fatal("different port: isSelf = true, want false")
	}
	// Wildcard listener: loopback targets are self; others via routing lookup.
	fc.local = &net.UDPAddr{Port: 34568}
	if !srv.isSelf(mustUDPAddr(t, "127.0.0.1:34568")) {
		t.Fatal("wildcard + loopback: isSelf = false, want true")
	}
}
