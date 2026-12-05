package server

import (
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/kane/uchat/src/store"
)

type eventSink struct {
	mu     sync.Mutex
	events []Event
}

func (s *eventSink) Publish(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, e)
}

func (s *eventSink) snapshot() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Event(nil), s.events...)
}

func (s *eventSink) reset() {
	s.mu.Lock()
	s.events = nil
	s.mu.Unlock()
}

func TestConnectPublishesNewPeerOnly(t *testing.T) {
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
	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != EventPeer {
		t.Fatalf("events = %+v, want one peer event", events)
	}
	var info PeerInfo
	if err := json.Unmarshal(events[0].Data, &info); err != nil {
		t.Fatalf("unmarshal peer event: %v", err)
	}
	if info.Address != address || info.Status != PeerStatusOnline {
		t.Fatalf("unexpected peer event: %+v", info)
	}

	if err := srv.Connect(address); err != nil {
		t.Fatalf("second Connect failed: %v", err)
	}
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("known peer republished: %d events", got)
	}
}

func TestLearnPeerPublishesIdentityChanges(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	sink := &eventSink{}
	srv.SetEventSink(sink)
	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 59998}

	srv.learnPeer(addr, "bob", ModeNode)
	srv.learnPeer(addr, "bob", ModeNode)
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("unchanged identity published: %d events", got)
	}

	srv.learnPeer(addr, "carol", ModeNode)
	events := sink.snapshot()
	if len(events) != 2 {
		t.Fatalf("identity change not published: %d events", len(events))
	}
	var info PeerInfo
	if err := json.Unmarshal(events[1].Data, &info); err != nil {
		t.Fatalf("unmarshal peer event: %v", err)
	}
	if info.Name != "carol" {
		t.Fatalf("peer name = %q, want carol", info.Name)
	}
}

func TestTouchPeerPublishesReturnOnline(t *testing.T) {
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

	srv.mu.Lock()
	p := srv.peers[address]
	addr := p.addr
	p.missed = 2
	srv.mu.Unlock()
	sink.reset()

	if !srv.touchPeer(addr) {
		t.Fatal("known peer not found")
	}
	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != EventPeer {
		t.Fatalf("events = %+v, want one online peer event", events)
	}
	srv.touchPeer(addr)
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("online peer republished: %d events", got)
	}
}

func TestCheckPeersPublishesStatusChanges(t *testing.T) {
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

	now := time.Now()
	interval := 100 * time.Millisecond
	srv.mu.Lock()
	p := srv.peers[address]
	p.lastActivity = now.Add(-250 * time.Millisecond)
	p.missed = 0
	srv.mu.Unlock()
	sink.reset()

	srv.checkPeers(now, interval)
	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != EventPeer {
		t.Fatalf("absent transition events = %+v, want one", events)
	}
	var info PeerInfo
	if err := json.Unmarshal(events[0].Data, &info); err != nil {
		t.Fatalf("unmarshal peer event: %v", err)
	}
	if info.Status != PeerStatusAbsent {
		t.Fatalf("status = %q, want absent", info.Status)
	}

	srv.checkPeers(now, interval)
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("unchanged status republished: %d events", got)
	}

	srv.checkPeers(now.Add(200*time.Millisecond), interval)
	events = sink.snapshot()
	if len(events) != 2 {
		t.Fatalf("offline transition events = %d, want 2", len(events))
	}
	if err := json.Unmarshal(events[1].Data, &info); err != nil {
		t.Fatalf("unmarshal offline event: %v", err)
	}
	if info.Status != PeerStatusOffline {
		t.Fatalf("status = %q, want offline", info.Status)
	}
}

func TestMessageAndAckEvents(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv, err := New(0, st, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()
	address := peer.LocalAddr().String()
	if err := srv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	sink := &eventSink{}
	srv.SetEventSink(sink)
	if err := srv.SendMsg(address, "hello"); err != nil {
		t.Fatalf("SendMsg failed: %v", err)
	}

	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != EventMessage {
		t.Fatalf("send events = %+v, want one message", events)
	}
	var stored store.Message
	if err := json.Unmarshal(events[0].Data, &stored); err != nil {
		t.Fatalf("unmarshal message event: %v", err)
	}
	if stored.ID == 0 || stored.Checksum == "" || stored.Message != "hello" {
		t.Fatalf("incomplete message event: %+v", stored)
	}

	srv.markDelivered(stored.Checksum)
	events = sink.snapshot()
	if len(events) != 2 || events[1].Type != EventMessageAck {
		t.Fatalf("ack events = %+v, want message_ack", events)
	}
	var ack ackPayload
	if err := json.Unmarshal(events[1].Data, &ack); err != nil {
		t.Fatalf("unmarshal ack: %v", err)
	}
	if ack.Checksum != stored.Checksum || !ack.Delivered {
		t.Fatalf("unexpected ack: %+v", ack)
	}
}

func TestDuplicateRecordDoesNotPublish(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv, err := New(0, st, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	sink := &eventSink{}
	srv.SetEventSink(sink)
	srv.recordIfChat("alice", "bob", "hello", "same", "", nil)
	srv.recordIfChat("alice", "bob", "hello", "same", "", nil)

	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != EventMessage {
		t.Fatalf("duplicate events = %+v, want one message", events)
	}
}

func TestLearnPeerPublishesBurst(t *testing.T) {
	srv, err := New(0, nil, "alice", ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	sink := &eventSink{}
	srv.SetEventSink(sink)
	const peers = 200
	for i := range peers {
		addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 20000 + i}
		srv.learnPeer(addr, fmt.Sprintf("p%d", i), ModeNode)
	}
	events := sink.snapshot()
	if len(events) != peers {
		t.Fatalf("events = %d, want %d", len(events), peers)
	}
	for _, event := range events {
		if event.Type != EventPeer {
			t.Fatalf("event type = %q, want peer", event.Type)
		}
	}
}
