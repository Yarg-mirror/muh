package server

import (
	"errors"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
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

// --- fake transport ---------------------------------------------------------

type fakePacket struct {
	data   []byte
	remote *net.UDPAddr
}

// fakeConn is a scripted udpSocket: queued inbound packets, captured
// writes, injectable errors. Empty inbound reads report net.ErrClosed so
// Serve/DiscoverEndpoint loops terminate deterministically.
type fakeConn struct {
	mu       sync.Mutex
	inbound  []fakePacket
	writes   [][]byte
	writeErr error
	onWrite  func(data []byte, addr *net.UDPAddr)
	local    *net.UDPAddr
}

func newFakeConn() *fakeConn {
	return &fakeConn{local: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 34568}}
}

var _ udpSocket = (*fakeConn)(nil)

func (f *fakeConn) ReadFromUDP(b []byte) (int, *net.UDPAddr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.inbound) == 0 {
		return 0, nil, net.ErrClosed
	}
	packet := f.inbound[0]
	f.inbound = f.inbound[1:]
	return copy(b, packet.data), packet.remote, nil
}

func (f *fakeConn) WriteToUDP(data []byte, _ *net.UDPAddr) (int, error) {
	f.mu.Lock()
	if f.writeErr != nil {
		err := f.writeErr
		f.mu.Unlock()
		return 0, err
	}
	copied := append([]byte(nil), data...)
	f.writes = append(f.writes, copied)
	hook := f.onWrite
	f.mu.Unlock()
	if hook != nil {
		hook(copied, nil)
	}
	return len(data), nil
}

func (f *fakeConn) SetReadDeadline(time.Time) error { return nil }
func (f *fakeConn) Close() error                    { return nil }
func (f *fakeConn) LocalAddr() net.Addr             { return f.local }

func (f *fakeConn) enqueue(data []byte, remote *net.UDPAddr) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inbound = append(f.inbound, fakePacket{data: data, remote: remote})
}

func (f *fakeConn) writtenEnvelopes(t *testing.T) []*envelope.Envelope {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	envs := make([]*envelope.Envelope, 0, len(f.writes))
	for _, raw := range f.writes {
		env := &envelope.Envelope{}
		if err := env.UnmarshalBinary(raw); err != nil {
			t.Fatalf("decode captured write: %v", err)
		}
		envs = append(envs, env)
	}
	return envs
}

func fakeServer(fc *fakeConn) *Server {
	return &Server{
		Conn:      fc,
		peers:     make(map[string]*peer),
		retries:   make(map[string]*retryEntry),
		stopCh:    make(chan struct{}),
		serveDone: make(chan struct{}),
		name:      "me",
		mode:      ModeNode,
		jitterMax: defaultPingJitterMax,
	}
}

func buildPacket(t *testing.T, typ envelope.EnvelopeType, payload []byte, remote *net.UDPAddr) []byte {
	t.Helper()
	env := envelope.New(typ)
	env.Payload = payload
	env.SenderID = envelope.Fingerprint(remote.String())
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal %s packet: %v", typ, err)
	}
	return data
}

func TestFakeConnHelloRepliesHelloAckAndPing(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "127.0.0.1:9301")
	payload, err := envelope.EncodeHello(ModeNode, "bob", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv.handleDatagram(remote, buildPacket(t, envelope.HELLO, payload, remote))
	writes := fc.writtenEnvelopes(t)
	if len(writes) != 2 || writes[0].Type != envelope.HELLO_ACK || writes[1].Type != envelope.PING {
		t.Fatalf("writes = %v, want [HELLO_ACK PING]", envelopeTypes(writes))
	}
	infos := srv.PeerInfos()
	if len(infos) != 1 || infos[0].Name != "bob" {
		t.Fatalf("PeerInfos = %+v, want bob learned", infos)
	}
}

func envelopeTypes(envs []*envelope.Envelope) []envelope.EnvelopeType {
	types := make([]envelope.EnvelopeType, len(envs))
	for i, env := range envs {
		types[i] = env.Type
	}
	return types
}

func TestFakeConnPingGetsPongAndMessageGetsAck(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "127.0.0.1:9302")
	insertPeer(t, srv, remote.String(), &peer{connected: true, name: "bob"})

	srv.handleDatagram(remote, buildPacket(t, envelope.PING, nil, remote))
	srv.handleDatagram(remote, buildPacket(t, envelope.MSG, []byte("hello"), remote))
	writes := fc.writtenEnvelopes(t)
	if got := envelopeTypes(writes); len(got) != 2 || got[0] != envelope.PONG || got[1] != envelope.MSG_ACK {
		t.Fatalf("writes = %v, want [PONG MSG_ACK]", got)
	}
	if len(writes[1].Payload) != 32 {
		t.Fatalf("MSG_ACK payload len = %d, want 32", len(writes[1].Payload))
	}
}

func TestFakeConnUnknownMessageRejected(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "127.0.0.1:9303")
	srv.handleDatagram(remote, buildPacket(t, envelope.MSG, []byte("hi"), remote))
	writes := fc.writtenEnvelopes(t)
	if len(writes) != 1 || writes[0].Type != envelope.REJECT {
		t.Fatalf("writes = %v, want [REJECT]", envelopeTypes(writes))
	}
	reason, err := envelope.DecodeReject(writes[0].Payload)
	if err != nil || reason != envelope.RejectUnknownPeer {
		t.Fatalf("reject reason = %d err=%v, want RejectUnknownPeer", reason, err)
	}
}

func TestFakeConnServeDropsOversizeThenAnswersPing(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "127.0.0.1:9304")
	insertPeer(t, srv, remote.String(), &peer{connected: true, name: "bob"})
	fc.enqueue(make([]byte, MaxMessageSize+1), remote)
	fc.enqueue(buildPacket(t, envelope.PING, nil, remote), remote)
	srv.Serve() // fake returns ErrClosed when queue drains
	writes := fc.writtenEnvelopes(t)
	if got := envelopeTypes(writes); len(got) != 1 || got[0] != envelope.PONG {
		t.Fatalf("writes = %v, want only [PONG] (oversize dropped)", got)
	}
}

func TestFakeConnWriteFailureUntracksRetry(t *testing.T) {
	fc := newFakeConn()
	fc.writeErr = errors.New("write boom")
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "127.0.0.1:9305")
	insertPeer(t, srv, remote.String(), &peer{connected: true, name: "bob"})
	if err := srv.SendMsg(remote.String(), "hi"); err == nil {
		t.Fatal("SendMsg with failing conn = nil, want error")
	}
	srv.retryMu.Lock()
	retries := len(srv.retries)
	srv.retryMu.Unlock()
	if retries != 0 {
		t.Fatalf("retries after failed send = %d, want 0 (untracked on error)", retries)
	}
}

func TestFakeConnDiscoverEndpointSkipsForeignAndBadNonce(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	observer := mustUDPAddr(t, "127.0.0.1:9999")
	foreign := mustUDPAddr(t, "127.0.0.1:8888")
	const observed = "203.0.113.7:34568"
	replied := false
	fc.onWrite = func(data []byte, _ *net.UDPAddr) {
		if replied {
			return
		}
		query := &envelope.Envelope{}
		if err := query.UnmarshalBinary(data); err != nil || query.Type != envelope.ENDPOINT_QUERY {
			return
		}
		replied = true
		nonce, err := envelope.DecodeEndpointQuery(query.Payload)
		if err != nil {
			t.Fatalf("decode query nonce: %v", err)
		}
		// Foreign PING first: processed via handleDatagram, loop continues.
		fc.enqueue(buildPacket(t, envelope.PING, nil, foreign), foreign)
		wrong := nonce
		wrong[0] ^= 0xFF
		reply := func(n [envelope.EndpointNonceSize]byte) []byte {
			env := envelope.New(envelope.ENDPOINT_REPLY)
			env.Payload, err = envelope.EncodeEndpointReply(n, observed)
			if err != nil {
				t.Fatal(err)
			}
			env.SenderID = envelope.Fingerprint(observer.String())
			raw, err := env.MarshalBinary()
			if err != nil {
				t.Fatal(err)
			}
			return raw
		}
		fc.enqueue(reply(wrong), observer)
		fc.enqueue(reply(nonce), observer)
	}
	if err := srv.DiscoverEndpoint(observer.String()); err != nil {
		t.Fatalf("DiscoverEndpoint: %v", err)
	}
	advertised := srv.advertised.Load()
	if advertised == nil || advertised.String() != observed {
		t.Fatalf("advertised = %v, want %s", advertised, observed)
	}
}

// TestConcurrentHammerKeepsInvariants hammers shared peer state from many
// goroutines. It asserts structural invariants only (exact state is
// nondeterministic by design); the race detector, enabled by `make
// check`, is the real assertion.
func TestConcurrentHammerKeepsInvariants(t *testing.T) {
	srv := unitServer(t)
	go srv.Serve()

	addrs := make([]*net.UDPAddr, 8)
	for i := range addrs {
		addrs[i] = mustUDPAddr(t, "127.0.0.1:"+strconv.Itoa(9400+i))
		insertPeer(t, srv, addrs[i].String(), &peer{connected: i%2 == 0, name: "seed"})
	}
	srv.mu.Lock()
	srv.connectedCount = 4
	srv.mu.Unlock()

	var wg sync.WaitGroup
	for g := range 6 {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := range 200 {
				addr := addrs[(g+i)%len(addrs)]
				switch i % 6 {
				case 0:
					srv.learnPeer(addr, "peer", ModeNode, i%10, nil)
				case 1:
					_ = srv.PeerInfos()
				case 2:
					_ = srv.hasPeer(addr)
					srv.touchPeer(addr, true)
				case 3:
					_ = srv.advertisedPeerCount(addr)
					_ = srv.endpointID(addr)
				case 4:
					_ = srv.SetAdvertise("127.0.0.1:34568")
				case 5:
					srv.collectPeerChecks(time.Now(), time.Second)
					srv.recordRtt(addr, time.Millisecond, i%5)
				}
			}
		}(g)
	}
	wg.Wait()

	srv.mu.RLock()
	connected := 0
	for _, p := range srv.peers {
		if p.connected {
			connected++
		}
	}
	count, total := srv.connectedCount, len(srv.peers)
	srv.mu.RUnlock()
	if count != connected {
		t.Fatalf("connectedCount = %d, want %d (actual connected peers)", count, connected)
	}
	if total > maxPeers {
		t.Fatalf("peers = %d, want <= maxPeers %d", total, maxPeers)
	}
}
