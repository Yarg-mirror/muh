package server

import (
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
)

func TestConnectNormalizesAddress(t *testing.T) {
	listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer listener.Close()

	alias := fmt.Sprintf("localhost:%d", listener.LocalAddr().(*net.UDPAddr).Port)
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	if err := srv.Connect(alias); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	expected, err := net.ResolveUDPAddr("udp", alias)
	if err != nil {
		t.Fatalf("resolve alias: %v", err)
	}
	srv.mu.RLock()
	_, canonical := srv.peers[expected.String()]
	_, rawAlias := srv.peers[alias]
	srv.mu.RUnlock()
	if !canonical || rawAlias {
		t.Fatalf("peer key not normalized: canonical=%v alias=%v",
			canonical, rawAlias)
	}

	if err := srv.SendMsg(alias, "hello"); err != nil {
		t.Fatalf("SendMsg via alias failed: %v", err)
	}
	if err := listener.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	buf := make([]byte, MaxMessageSize)
	for {
		n, _, err := listener.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("read message: %v", err)
		}
		env := &envelope.Envelope{}
		if err := env.UnmarshalBinary(buf[:n]); err != nil {
			t.Fatalf("decode datagram: %v", err)
		}
		if env.Type == envelope.HELLO {
			continue
		}
		if env.Type != envelope.MSG || string(env.Payload) != "hello" {
			t.Fatalf("unexpected datagram type=%v payload=%q",
				env.Type, env.Payload)
		}
		return
	}
}

// connectLive registers a peer and completes its handshake.
func connectLive(t *testing.T, srv *Server, address string) *peer {
	t.Helper()
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	srv.mu.Lock()
	peer := srv.peers[address]
	addr := peer.addr
	srv.mu.Unlock()
	srv.learnPeer(addr, "peer", ModeNode, 0, nil)
	return peer
}

func TestConnectWaitsForHandshake(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	sink := &eventSink{}
	srv.SetEventSink(sink)
	const address = "127.0.0.1:59999"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if got := len(srv.PeerInfos()); got != 0 {
		t.Fatalf("pending peer must not be listed: %d peers", got)
	}
	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("pending peer must not publish: %d events", got)
	}

	srv.mu.Lock()
	addr := srv.peers[address].addr
	srv.mu.Unlock()
	srv.learnPeer(addr, "bob", ModeNode, 0, nil)

	infos := srv.PeerInfos()
	if len(infos) != 1 || infos[0].Name != "bob" {
		t.Fatalf("peer not listed after handshake: %+v", infos)
	}
	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != EventPeer {
		t.Fatalf("handshake events = %+v, want one peer event", events)
	}
}

func TestPingJitterBounds(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	for range 100 {
		jitter := srv.newPingJitter()
		if jitter < 0 || jitter > srv.jitterMax {
			t.Fatalf("jitter %v outside [0, %v]", jitter, srv.jitterMax)
		}
	}
	srv.jitterMax = 0
	if got := srv.newPingJitter(); got != 0 {
		t.Fatalf("disabled jitter = %v, want 0", got)
	}
}

func TestClampPeerCount(t *testing.T) {
	tests := map[int]int{
		-5:    0,
		0:     0,
		200:   200,
		201:   200,
		65535: 200,
	}
	for in, want := range tests {
		if got := clampPeerCount(in); got != want {
			t.Errorf("clampPeerCount(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestCheckPeersCleansPendingWithZeroInterval(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59998"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	now := time.Now()
	srv.mu.Lock()
	peer := srv.peers[address]
	peer.helloRetries = maxHelloRetries
	peer.lastActivity = now.Add(-helloRetryInterval)
	srv.mu.Unlock()

	srv.checkPeers(now, 0)
	srv.mu.RLock()
	_, still := srv.peers[address]
	srv.mu.RUnlock()
	if still {
		t.Fatal("pending peer survived cleanup with a zero interval")
	}
}

func TestTouchPeerRejectsPendingUntilHandshake(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59999"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	srv.mu.Lock()
	peer := srv.peers[address]
	addr := peer.addr
	before := peer.lastActivity
	srv.mu.Unlock()

	known, accepted := srv.touchPeer(addr, false)
	if !known || accepted {
		t.Fatalf("pending peer accepted without handshake: known=%v accepted=%v",
			known, accepted)
	}
	srv.mu.RLock()
	unchanged := peer.lastActivity.Equal(before)
	srv.mu.RUnlock()
	if !unchanged {
		t.Fatal("rejected envelope refreshed pending activity")
	}

	known, accepted = srv.touchPeer(addr, true)
	if !known || !accepted {
		t.Fatalf("handshake envelope rejected: known=%v accepted=%v",
			known, accepted)
	}
}

func TestPendingPeerRetriesThenRemoves(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59999"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	srv.mu.Lock()
	peer := srv.peers[address]
	base := peer.lastActivity
	retries := peer.helloRetries
	srv.mu.Unlock()
	if retries != 1 {
		t.Fatalf("initial hello retries = %d, want 1", retries)
	}

	interval := 100 * time.Millisecond
	srv.checkPeers(base.Add(time.Second), interval)
	srv.mu.RLock()
	retries = peer.helloRetries
	srv.mu.RUnlock()
	if retries != 1 {
		t.Fatalf("peer retried before the interval: %d", retries)
	}

	srv.checkPeers(base.Add(2*time.Second), interval)
	srv.mu.RLock()
	retries = peer.helloRetries
	srv.mu.RUnlock()
	if retries != 2 {
		t.Fatalf("second HELLO not sent: retries=%d", retries)
	}

	srv.checkPeers(base.Add(4*time.Second), interval)
	srv.mu.RLock()
	retries = peer.helloRetries
	srv.mu.RUnlock()
	if retries != maxHelloRetries {
		t.Fatalf("third HELLO not sent: retries=%d", retries)
	}

	srv.checkPeers(base.Add(6*time.Second), interval)
	srv.mu.RLock()
	_, exists := srv.peers[address]
	srv.mu.RUnlock()
	if exists {
		t.Fatal("pending peer must be removed after the last retry")
	}
	if got := len(srv.PeerInfos()); got != 0 {
		t.Fatalf("removed pending peer still listed: %d", got)
	}
}

func TestCheckPeersPingsThenRemoves(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	srv.jitterMax = 0

	sink := &eventSink{}
	srv.SetEventSink(sink)
	const address = "127.0.0.1:59999"
	peer := connectLive(t, srv, address)
	sink.reset()

	now := time.Now()
	interval := 100 * time.Millisecond
	srv.mu.Lock()
	peer.lastActivity = now.Add(-250 * time.Millisecond)
	peer.missed = 0
	srv.mu.Unlock()

	srv.checkPeers(now, interval)
	srv.mu.RLock()
	missed := peer.missed
	_, exists := srv.peers[address]
	srv.mu.RUnlock()
	if !exists || missed != 2 {
		t.Fatalf("peer pinged incorrectly: missed=%d exists=%v", missed, exists)
	}
	if got := len(srv.PeerInfos()); got != 1 {
		t.Fatalf("live peer removed early: %d peers", got)
	}

	srv.checkPeers(now, interval)
	srv.mu.RLock()
	missed = peer.missed
	_, exists = srv.peers[address]
	srv.mu.RUnlock()
	if missed != 2 || !exists {
		t.Fatalf("peer pinged twice or removed too early: missed=%d exists=%v",
			missed, exists)
	}

	expired := now.Add(time.Duration(maxIdleIntervals+1) * interval)
	srv.checkPeers(expired, interval)
	srv.mu.RLock()
	_, exists = srv.peers[address]
	srv.mu.RUnlock()
	if exists {
		t.Fatal("idle peer must be removed")
	}
	if got := len(srv.PeerInfos()); got != 0 {
		t.Fatalf("removed peer still listed: %d peers", got)
	}
	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != EventPeers {
		t.Fatalf("removal events = %+v, want one peers event", events)
	}
}

func TestTouchPeerResetsLiveness(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59999"
	peer := connectLive(t, srv, address)
	addr := peer.addr

	srv.mu.Lock()
	peer.lastActivity = time.Now().Add(-time.Hour)
	peer.missed = 2
	srv.mu.Unlock()

	if known, _ := srv.touchPeer(addr, true); !known {
		t.Fatal("known peer must be found")
	}

	srv.mu.RLock()
	missed := peer.missed
	active := time.Since(peer.lastActivity) < time.Second
	srv.mu.RUnlock()
	if missed != 0 || !active {
		t.Fatalf("activity not reset: missed=%d active=%v", missed, active)
	}
	if got := len(srv.PeerInfos()); got != 1 {
		t.Fatalf("peer missing after touch: %d peers", got)
	}
	if known, _ := srv.touchPeer(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, true); known {
		t.Fatal("unknown address must not be found")
	}
}
