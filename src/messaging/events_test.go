package messaging

import (
	"encoding/json"
	"net"
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func TestMessageAndAckEvents(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()

	meshSrv, service := newServiceNode(t, "alice", messageStore)

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()
	address := peer.LocalAddr().String()
	if err := meshSrv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	sink := &fakeSink{}
	meshSrv.SetEventSink(sink)
	if err := service.SendMsg(address, "hello"); err != nil {
		t.Fatalf("SendMsg failed: %v", err)
	}

	events := sink.events
	if len(events) != 1 || events[0].Type != mesh.EventMessage {
		t.Fatalf("send events = %+v, want one message", events)
	}
	var stored store.Message
	if err := json.Unmarshal(events[0].Data, &stored); err != nil {
		t.Fatalf("unmarshal message event: %v", err)
	}
	if stored.ID == 0 || stored.Checksum == "" || stored.Message != "hello" {
		t.Fatalf("incomplete message event: %+v", stored)
	}

	service.markDelivered(stored.Checksum)
	events = sink.events
	if len(events) != 2 || events[1].Type != mesh.EventMessageAck {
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
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()

	meshSrv, service := newServiceNode(t, "alice", messageStore)
	sink := &fakeSink{}
	meshSrv.SetEventSink(sink)
	service.recordIfChat("alice", "bob", "hello", "same", "", nil)
	service.recordIfChat("alice", "bob", "hello", "same", "", nil)

	events := sink.events
	if len(events) != 1 || events[0].Type != mesh.EventMessage {
		t.Fatalf("duplicate events = %+v, want one message", events)
	}
}
