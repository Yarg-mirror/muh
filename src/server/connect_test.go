package server

import (
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

func TestConnectRejectsUnusableTargets(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	for _, target := range []string{
		"127.0.0.1:0",
		"0.0.0.0:34568",
		"[::]:34568",
		"224.0.0.1:34568",
		"255.255.255.255:34568",
	} {
		if err := srv.Connect(target); !errors.Is(err, ErrInvalidPeerAddress) {
			t.Fatalf("Connect(%q) = %v, want ErrInvalidPeerAddress", target, err)
		}
	}
	srv.mu.RLock()
	count := len(srv.peers)
	srv.mu.RUnlock()
	if count != 0 {
		t.Fatalf("invalid targets created %d peer entries", count)
	}
}

func TestDiscoverEndpoint(t *testing.T) {
	observer, err := New(0, nil, "observer", ModeNode)
	if err != nil {
		t.Fatalf("New observer failed: %v", err)
	}
	defer observer.Close()
	go observer.Serve()

	client, err := New(0, nil, "client", ModeNode)
	if err != nil {
		t.Fatalf("New client failed: %v", err)
	}
	defer client.Close()

	observerPort := observer.Conn.LocalAddr().(*net.UDPAddr).Port
	observerAddress := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: observerPort}
	if err := client.DiscoverEndpoint(observerAddress.String()); err != nil {
		t.Fatalf("DiscoverEndpoint failed: %v", err)
	}
	srvPort := client.Conn.LocalAddr().(*net.UDPAddr).Port
	advertised := client.advertised.Load()
	if advertised == nil || advertised.Port != srvPort ||
		!advertised.IP.IsLoopback() {
		t.Fatalf("discovered endpoint = %v, want loopback:%d",
			advertised, srvPort)
	}
}

func TestDiscoverEndpointProcessesOtherPackets(t *testing.T) {
	observer, err := net.ListenUDP("udp4",
		&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen observer: %v", err)
	}
	defer observer.Close()

	client, err := New(0, nil, "client", ModeNode)
	if err != nil {
		t.Fatalf("New client failed: %v", err)
	}
	defer client.Close()

	peer, err := net.ListenUDP("udp4",
		&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()

	querySeen := make(chan struct{})
	go func() {
		buf := make([]byte, 2048)
		observer.SetReadDeadline(time.Now().Add(time.Second))
		if _, _, err := observer.ReadFromUDP(buf); err == nil {
			close(querySeen)
		}
	}()

	done := make(chan error, 1)
	go func() {
		done <- client.DiscoverEndpoint(observer.LocalAddr().String())
	}()
	select {
	case <-querySeen:
	case <-time.After(time.Second):
		t.Fatal("endpoint query not sent")
	}

	peerID, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate peer identity: %v", err)
	}
	payload, err := envelope.EncodeHello(ModeNode, "during", 0, peerID.PublicKey())
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	hello := &envelope.Envelope{Type: envelope.HELLO, Payload: payload, SenderID: peerID.ID(), RecipientID: client.ID(), Flags: envelope.FlagsSigned}
	raw, err := hello.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal hello: %v", err)
	}
	raw = append(raw, peerID.Sign(raw)...)
	dst := &net.UDPAddr{
		IP:   net.IPv4(127, 0, 0, 1),
		Port: client.Conn.LocalAddr().(*net.UDPAddr).Port,
	}
	if _, err := peer.WriteToUDP(raw, dst); err != nil {
		t.Fatalf("write hello: %v", err)
	}

	<-done
	for _, info := range client.PeerInfos() {
		if info.Name == "during" {
			return
		}
	}
	t.Fatalf("HELLO received during discovery was dropped: %+v",
		client.PeerInfos())
}

func TestDiscoverEndpointRejectsInvalidObserver(t *testing.T) {
	srv, err := New(0, nil, "client", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	if err := srv.DiscoverEndpoint("not-a-peer"); !errors.Is(err, ErrInvalidPeerAddress) {
		t.Fatalf("DiscoverEndpoint = %v, want ErrInvalidPeerAddress", err)
	}
}

func TestSetAdvertise(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const endpoint = "203.0.113.10:34568"
	if err := srv.SetAdvertise(endpoint); err != nil {
		t.Fatalf("SetAdvertise failed: %v", err)
	}
	want := envelope.Fingerprint(endpoint)
	got := srv.endpointID(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59999})
	if got != want {
		t.Fatalf("endpoint fingerprint = %x, want %x", got, want)
	}

	for _, invalid := range []string{
		"not-a-peer",
		"127.0.0.1:0",
		"0.0.0.0:34568",
		"224.0.0.1:34568",
	} {
		if err := srv.SetAdvertise(invalid); !errors.Is(err, ErrInvalidPeerAddress) {
			t.Fatalf("SetAdvertise(%q) = %v, want ErrInvalidPeerAddress", invalid, err)
		}
	}
}

func TestConnectRejectsSelf(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	port := srv.Conn.LocalAddr().(*net.UDPAddr).Port
	target := fmt.Sprintf("127.0.0.1:%d", port)
	if err := srv.Connect(target); !errors.Is(err, ErrInvalidPeerAddress) {
		t.Fatalf("Connect(self) = %v, want ErrInvalidPeerAddress", err)
	}
	srv.mu.RLock()
	count := len(srv.peers)
	srv.mu.RUnlock()
	if count != 0 {
		t.Fatalf("self connection created %d peer entries", count)
	}
}

func TestConnectRejectsInvalidAddress(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	if err := srv.Connect("not-a-peer"); !errors.Is(err, ErrInvalidPeerAddress) {
		t.Fatalf("Connect(invalid) = %v, want ErrInvalidPeerAddress", err)
	}
	srv.mu.RLock()
	count := len(srv.peers)
	srv.mu.RUnlock()
	if count != 0 {
		t.Fatalf("invalid address created %d peer entries", count)
	}
}

func TestRejectFullDropsPendingPeer(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	const address = "127.0.0.1:59997"
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	srv.mu.RLock()
	addr := srv.peers[address].addr
	srv.mu.RUnlock()

	srv.handleReject(addr, envelope.RejectFull)
	srv.mu.RLock()
	_, still := srv.peers[address]
	srv.mu.RUnlock()
	if still {
		t.Fatal("pending peer survived a full REJECT")
	}
}

func TestConnectRejectsWhenFull(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	srv.mu.Lock()
	for i := 0; i < maxPeers; i++ {
		addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40000 + i}
		srv.peers[addr.String()] = &peer{addr: addr, connected: true}
	}
	srv.mu.Unlock()

	if err := srv.Connect("127.0.0.1:59999"); !errors.Is(err, ErrPeerLimitReached) {
		t.Fatalf("full peer list = %v, want ErrPeerLimitReached", err)
	}
}

func TestDiscoverEndpointWhileServingFails(t *testing.T) {
	srv, err := New(0, nil, "disc", ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()
	go srv.Serve()
	deadline := time.Now().Add(2 * time.Second)
	for !srv.isServing() {
		if time.Now().After(deadline) {
			t.Fatal("Serve never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := srv.DiscoverEndpoint("127.0.0.1:9"); err == nil {
		t.Fatal("DiscoverEndpoint while serving = nil, want error")
	}
}

func TestStartPingTwiceStartsOnce(t *testing.T) {
	srv, err := New(0, nil, "ping2", ModeNode)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()
	srv.StartPing(time.Second)
	srv.StartPing(time.Second) // must be a no-op, Close waits for one loop
}
