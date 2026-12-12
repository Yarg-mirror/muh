package server

import (
	"fmt"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
)

func TestCloseSendsGoodbyeToAllConnectedPeers(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	const connected = 60 // > PEERS exchange cap (50): shutdown fan-out is uncapped
	for i := range connected {
		insertPeer(t, srv, fmt.Sprintf("127.0.0.1:%d", 20000+i), &peer{connected: true, name: "peer"})
	}
	for i := range 5 { // pending peers are not recipients
		insertPeer(t, srv, fmt.Sprintf("127.0.0.1:%d", 20100+i), &peer{name: "pending"})
	}

	before := time.Now().Add(-time.Second)
	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	after := time.Now().Add(time.Second)

	envs := fc.writtenEnvelopes(t)
	if len(envs) != connected {
		t.Fatalf("goodbye writes = %d, want %d (all connected, pending excluded)", len(envs), connected)
	}
	recipients := make(map[[16]byte]bool)
	for _, env := range envs {
		if env.Type != envelope.GOODBYE {
			t.Fatalf("written type = %v, want GOODBYE", env.Type)
		}
		ts, err := envelope.DecodeGoodbye(env.Payload)
		if err != nil {
			t.Fatalf("decode goodbye payload: %v", err)
		}
		if ts.Before(before) || ts.After(after) {
			t.Errorf("goodbye timestamp %v outside [%v, %v]", ts, before, after)
		}
		recipients[env.RecipientID] = true
	}
	if len(recipients) != connected {
		t.Errorf("distinct goodbye recipients = %d, want %d", len(recipients), connected)
	}
}

func TestHandleDatagramGoodbyeRemovesPeer(t *testing.T) {
	ts := time.Now().UTC()
	for _, connected := range []bool{true, false} {
		srv := fakeServer(newFakeConn())
		remote := mustUDPAddr(t, "127.0.0.1:21001")
		insertPeer(t, srv, remote.String(), &peer{connected: connected, name: "bob", lastActivity: ts})
		packet := buildPacket(t, envelope.GOODBYE, envelope.EncodeGoodbye(ts), remote)
		srv.handleDatagram(remote, packet)
		if srv.hasPeer(remote) {
			t.Errorf("connected=%v: peer still present after GOODBYE", connected)
		}
	}
}

func TestHandleDatagramOutOfWindowGoodbyeKeepsPeer(t *testing.T) {
	cases := []struct {
		name      string
		goodbyeAt time.Time
	}{
		{"stale", time.Now().UTC().Add(-time.Hour)},
		{"future", time.Now().UTC().Add(time.Hour)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			srv := fakeServer(newFakeConn())
			remote := mustUDPAddr(t, "127.0.0.1:21004")
			insertPeer(t, srv, remote.String(), &peer{connected: true, name: "bob"})
			packet := buildPacket(t, envelope.GOODBYE,
				envelope.EncodeGoodbye(testCase.goodbyeAt), remote)
			srv.handleDatagram(remote, packet)
			if !srv.hasPeer(remote) {
				t.Errorf("%s GOODBYE removed the peer", testCase.name)
			}
		})
	}
}

func TestHandleDatagramGoodbyeInvalidPayloadKeepsPeer(t *testing.T) {
	srv := fakeServer(newFakeConn())
	remote := mustUDPAddr(t, "127.0.0.1:21002")
	insertPeer(t, srv, remote.String(), &peer{connected: true, name: "bob"})
	packet := buildPacket(t, envelope.GOODBYE, []byte{1, 2, 3}, remote)
	srv.handleDatagram(remote, packet)
	if !srv.hasPeer(remote) {
		t.Error("peer removed by GOODBYE with invalid payload")
	}
}

func TestHandleDatagramGoodbyeFromUnknownPeer(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "127.0.0.1:21003")
	packet := buildPacket(t, envelope.GOODBYE, envelope.EncodeGoodbye(time.Now().UTC()), remote)
	srv.handleDatagram(remote, packet)
	if srv.hasPeer(remote) {
		t.Fatal("unknown GOODBYE sender was added as peer")
	}
	for _, env := range fc.writtenEnvelopes(t) {
		if env.Type == envelope.REJECT {
			return
		}
	}
	t.Error("unknown GOODBYE did not trigger REJECT unknown_peer")
}
