package server

import (
	"net"
	"testing"
	"time"

	"github.com/kane/uchat/src/envelope"
)

func unitServer(t *testing.T) *Server {
	t.Helper()
	srv, err := New(0, nil, "unit", ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { srv.Close() })
	return srv
}

func mustUDPAddr(t *testing.T, s string) *net.UDPAddr {
	t.Helper()
	addr, err := net.ResolveUDPAddr("udp", s)
	if err != nil {
		t.Fatalf("resolve %s: %v", s, err)
	}
	return addr
}

func insertPeer(t *testing.T, srv *Server, addr string, p *peer) string {
	t.Helper()
	parsed := mustUDPAddr(t, addr)
	p.addr = parsed
	srv.mu.Lock()
	defer srv.mu.Unlock()
	srv.peers[parsed.String()] = p
	return parsed.String()
}

func TestCollectPeerChecksDecisionTable(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	const interval = 10 * time.Second

	t.Run("pending due retries hello", func(t *testing.T) {
		srv := unitServer(t)
		key := insertPeer(t, srv, "127.0.0.1:9001", &peer{lastActivity: now.Add(-helloRetryInterval)})
		checks := srv.collectPeerChecks(now, interval)
		if len(checks.hellos) != 1 || checks.hellos[0].String() != key {
			t.Fatalf("hellos = %v, want [%s]", checks.hellos, key)
		}
		srv.mu.RLock()
		got := srv.peers[key]
		srv.mu.RUnlock()
		if got.helloRetries != 1 || !got.lastActivity.Equal(now) {
			t.Fatalf("peer after retry = %+v, want retries=1 activity=now", got)
		}
	})

	t.Run("pending not due is left alone", func(t *testing.T) {
		srv := unitServer(t)
		insertPeer(t, srv, "127.0.0.1:9002", &peer{lastActivity: now})
		if checks := srv.collectPeerChecks(now, interval); len(checks.hellos) != 0 {
			t.Fatalf("hellos = %v, want none", checks.hellos)
		}
	})

	t.Run("pending exhausted is removed", func(t *testing.T) {
		srv := unitServer(t)
		key := insertPeer(t, srv, "127.0.0.1:9003", &peer{
			lastActivity: now.Add(-helloRetryInterval), helloRetries: maxHelloRetries,
		})
		checks := srv.collectPeerChecks(now, interval)
		if len(checks.removedPending) != 1 || checks.removedPending[0] != key {
			t.Fatalf("removedPending = %v, want [%s]", checks.removedPending, key)
		}
		srv.mu.RLock()
		_, stillThere := srv.peers[key]
		srv.mu.RUnlock()
		if stillThere {
			t.Fatal("exhausted pending peer still in map")
		}
	})

	t.Run("connected expired is removed and uncounted", func(t *testing.T) {
		srv := unitServer(t)
		key := insertPeer(t, srv, "127.0.0.1:9004", &peer{
			connected: true, lastActivity: now.Add(-4 * interval),
		})
		srv.mu.Lock()
		srv.connectedCount = 1
		srv.mu.Unlock()
		checks := srv.collectPeerChecks(now, interval)
		if len(checks.removed) != 1 || checks.removed[0] != key {
			t.Fatalf("removed = %v, want [%s]", checks.removed, key)
		}
		if srv.connectedCount != 0 {
			t.Fatalf("connectedCount = %d, want 0 after expiry", srv.connectedCount)
		}
	})

	t.Run("connected missed interval queues ping with recipient name", func(t *testing.T) {
		srv := unitServer(t)
		key := insertPeer(t, srv, "127.0.0.1:9005", &peer{
			connected: true, name: "bob", lastActivity: now.Add(-25 * time.Second),
		})
		checks := srv.collectPeerChecks(now, interval)
		if len(checks.pings) != 1 {
			t.Fatalf("pings = %+v, want 1", checks.pings)
		}
		got := checks.pings[0]
		if got.key != key || got.recipient != "bob" || got.missed != 2 {
			t.Fatalf("ping = %+v, want key=%s recipient=bob missed=2", got, key)
		}
	})

	t.Run("connected jitter gate defers ping", func(t *testing.T) {
		srv := unitServer(t)
		insertPeer(t, srv, "127.0.0.1:9006", &peer{
			connected: true, lastActivity: now.Add(-15 * time.Second), pingJitter: 10 * time.Second,
		})
		if checks := srv.collectPeerChecks(now, interval); len(checks.pings) != 0 {
			t.Fatalf("pings = %+v, want none before jitter deadline", checks.pings)
		}
	})

	t.Run("connected fresh resets missed counter", func(t *testing.T) {
		srv := unitServer(t)
		key := insertPeer(t, srv, "127.0.0.1:9007", &peer{
			connected: true, lastActivity: now.Add(-time.Second), missed: 2,
		})
		srv.collectPeerChecks(now, interval)
		srv.mu.RLock()
		missed := srv.peers[key].missed
		srv.mu.RUnlock()
		if missed != 0 {
			t.Fatalf("missed = %d after fresh check, want 0", missed)
		}
	})
}

func TestClaimDueRetryBackoffAndExhaustion(t *testing.T) {
	srv := unitServer(t)
	now := time.Unix(1_700_000_000, 0)
	addr := mustUDPAddr(t, "127.0.0.1:9999")
	srv.retryMu.Lock()
	srv.retries["c1"] = &retryEntry{addr: addr, data: []byte("x"), nextAt: now.Add(time.Second)}
	srv.retryMu.Unlock()

	if _, ok := srv.claimDueRetry("c1", now); ok {
		t.Fatal("claim before due = ok, want not ok")
	}
	claim, ok := srv.claimDueRetry("c1", now.Add(2*time.Second))
	if !ok || claim.failed || claim.attempt != 1 {
		t.Fatalf("first claim = %+v ok=%v, want attempt 1", claim, ok)
	}
	srv.retryMu.Lock()
	nextAt := srv.retries["c1"].nextAt
	srv.retryMu.Unlock()
	if want := now.Add(2 * time.Second).Add(retryBackoff(1)); !nextAt.Equal(want) {
		t.Fatalf("nextAt after attempt1 = %v, want %v", nextAt, want)
	}
	// Exhaustion: attempts already at max and due -> failed + deleted.
	srv.retryMu.Lock()
	srv.retries["c1"].attempts = retryMaxAttempts
	srv.retries["c1"].nextAt = now
	srv.retryMu.Unlock()
	claim, ok = srv.claimDueRetry("c1", now)
	if !ok || !claim.failed {
		t.Fatalf("exhausted claim = %+v ok=%v, want failed", claim, ok)
	}
	srv.retryMu.Lock()
	_, stillThere := srv.retries["c1"]
	srv.retryMu.Unlock()
	if stillThere {
		t.Fatal("exhausted retry entry still present")
	}
	if _, ok := srv.claimDueRetry("missing", now); ok {
		t.Fatal("claim missing = ok, want not ok")
	}
}

func TestPeerLookupAndTouch(t *testing.T) {
	srv := unitServer(t)
	connectedAddr := "127.0.0.1:9101"
	insertPeer(t, srv, connectedAddr, &peer{connected: true, name: "bob", missed: 2})
	pendingAddr := "127.0.0.1:9102"
	insertPeer(t, srv, pendingAddr, &peer{})

	if !srv.hasPeer(mustUDPAddr(t, connectedAddr)) {
		t.Fatal("hasPeer(connected) = false")
	}
	if srv.hasPeer(mustUDPAddr(t, "127.0.0.1:9999")) {
		t.Fatal("hasPeer(unknown) = true")
	}
	known, accepted := srv.touchPeer(mustUDPAddr(t, pendingAddr), false)
	if !known || accepted {
		t.Fatalf("touchPeer(pending, no-allow) = %v,%v, want true,false", known, accepted)
	}
	known, accepted = srv.touchPeer(mustUDPAddr(t, pendingAddr), true)
	if !known || !accepted {
		t.Fatalf("touchPeer(pending, allow) = %v,%v, want true,true", known, accepted)
	}
	known, accepted = srv.touchPeer(mustUDPAddr(t, connectedAddr), false)
	if !known || !accepted {
		t.Fatalf("touchPeer(connected) = %v,%v, want true,true", known, accepted)
	}
	srv.mu.RLock()
	peer := srv.peers[mustUDPAddr(t, connectedAddr).String()]
	srv.mu.RUnlock()
	if peer.missed != 0 || peer.lastActivity.IsZero() {
		t.Fatalf("connected peer after touch missed=%d activity=%v, want 0 + refreshed", peer.missed, peer.lastActivity)
	}
	if known, _ := srv.touchPeer(mustUDPAddr(t, "127.0.0.1:9998"), true); known {
		t.Fatal("touchPeer(unknown) known = true, want false")
	}
}

func TestAdvertisedPeerCountPendingTarget(t *testing.T) {
	srv := unitServer(t)
	insertPeer(t, srv, "127.0.0.1:9201", &peer{connected: true})
	insertPeer(t, srv, "127.0.0.1:9202", &peer{})
	srv.mu.Lock()
	srv.connectedCount = 1
	srv.mu.Unlock()
	if got := srv.advertisedPeerCount(mustUDPAddr(t, "127.0.0.1:9201")); got != 1 {
		t.Fatalf("count for connected target = %d, want 1", got)
	}
	if got := srv.advertisedPeerCount(mustUDPAddr(t, "127.0.0.1:9202")); got != 2 {
		t.Fatalf("count for pending target = %d, want 2 (target +1)", got)
	}
	if got := srv.advertisedPeerCount(mustUDPAddr(t, "127.0.0.1:9299")); got != 2 {
		t.Fatalf("count for unknown target = %d, want 2", got)
	}
}

func TestPeerInfoLatencyPresence(t *testing.T) {
	p := &peer{name: "bob", mode: ModeNode, peerCount: 7, rtt: 1500 * time.Microsecond}
	withLatency := peerInfo("127.0.0.1:1", p, true)
	if withLatency.Address != "127.0.0.1:1" || withLatency.Name != "bob" ||
		withLatency.Mode != ModeNode || withLatency.PeerCount != 7 || withLatency.Latency != "1 ms" {
		t.Fatalf("peerInfo(true) = %+v", withLatency)
	}
	without := peerInfo("127.0.0.1:1", p, false)
	if without.Latency != "" {
		t.Fatalf("peerInfo(false).Latency = %q, want empty (JSON omitempty drops it)", without.Latency)
	}
	if without.PeerCount != 7 || without.Name != "bob" {
		t.Fatalf("peerInfo(false) = %+v, other fields must match", without)
	}
}

func TestAdmitPeerMatrix(t *testing.T) {
	srv := unitServer(t)
	remote := mustUDPAddr(t, "127.0.0.1:9301")
	correctSender := envelope.Fingerprint(remote.String())

	badSender := &envelope.Envelope{Type: envelope.MSG, SenderID: envelope.Fingerprint("other")}
	if srv.admitPeer(remote, badSender) {
		t.Fatal("bad sender fingerprint admitted")
	}
	badRecipient := &envelope.Envelope{
		Type: envelope.MSG, SenderID: correctSender, RecipientID: envelope.Fingerprint("other"),
	}
	if srv.admitPeer(remote, badRecipient) {
		t.Fatal("bad recipient fingerprint admitted")
	}
	unknownHello := &envelope.Envelope{Type: envelope.HELLO, SenderID: correctSender}
	if !srv.admitPeer(remote, unknownHello) {
		t.Fatal("HELLO from unknown peer not admitted")
	}
	unknownMsg := &envelope.Envelope{Type: envelope.MSG, SenderID: correctSender}
	if srv.admitPeer(remote, unknownMsg) {
		t.Fatal("MSG from unknown peer admitted")
	}
	// Known but still pending: MSG is rejected until handshake completes.
	insertPeer(t, srv, remote.String(), &peer{})
	if srv.admitPeer(remote, unknownMsg) {
		t.Fatal("MSG from pending peer admitted before handshake")
	}
}
