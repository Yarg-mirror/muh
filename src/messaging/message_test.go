package messaging

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/mesh"
)

func TestSendMsgRecordsLocalSender(t *testing.T) {
	rec := &recordingStore{}
	meshSrv, service := newServiceNode(t, "alice", rec)

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()

	addr := peer.LocalAddr().String()
	if err := meshSrv.Connect(addr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := service.SendMsg(addr, "hello"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got := rec.lastSender(); got != "alice" {
		t.Fatalf("recorded sender = %q, want alice", got)
	}
}

func TestSendMsgRejectsInvalidUTF8(t *testing.T) {
	rec := &recordingStore{}
	meshSrv, service := newServiceNode(t, "alice", rec)

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()

	addr := peer.LocalAddr().String()
	if err := meshSrv.Connect(addr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := service.SendMsg(addr, string([]byte{0xff})); err == nil {
		t.Fatal("SendMsg accepted invalid UTF-8")
	}
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("invalid message was recorded: %q", got)
	}
}

// TestServerRecordsControlLikeChat verifies chat bodies equal to control
// words are stored like any other message.
func TestServerRecordsControlLikeChat(t *testing.T) {
	rec := &recordingStore{}
	meshSrv, service := newServiceNode(t, "test", rec)

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer failed: %v", err)
	}
	defer peer.Close()

	addr := peer.LocalAddr().String()
	if err := meshSrv.Connect(addr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	for _, msg := range []string{"ping", "pong"} {
		if err := service.SendMsg(addr, msg); err != nil {
			t.Fatalf("SendMsg(%q) failed: %v", msg, err)
		}
	}

	msgs := rec.snapshot()
	if len(msgs) != 2 || msgs[0] != "ping" || msgs[1] != "pong" {
		t.Fatalf("control-like chat messages not recorded: %q", msgs)
	}
}

func TestServerDropsInvalidUTF8Message(t *testing.T) {
	rec := &recordingStore{}
	meshSrv, _ := newServiceNode(t, "test", rec)
	go meshSrv.Serve()

	peer := handshakePeer(t, meshSrv, "peer", 0)
	waitPeerInfo(t, meshSrv, "peer")

	peer.write(t, &envelope.Envelope{Type: envelope.MSG, Payload: []byte{0xff, 0xfe}})
	time.Sleep(100 * time.Millisecond)
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("invalid UTF-8 message was recorded: %q", got)
	}

	peer.write(t, &envelope.Envelope{Type: envelope.MSG, Payload: []byte("ok")})
	deadline := time.Now().Add(time.Second)
	for {
		if got := rec.snapshot(); len(got) == 1 && got[0] == "ok" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("valid message was not recorded: %q", rec.snapshot())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestServerDropsOversizedDatagram verifies a datagram larger than
// MaxMessageSize is dropped instead of being silently truncated.
func TestServerDropsOversizedDatagram(t *testing.T) {
	rec := &recordingStore{}
	meshSrv, _ := newServiceNode(t, "test", rec)
	go meshSrv.Serve()

	peer := handshakePeer(t, meshSrv, "peer", 0)
	waitPeerInfo(t, meshSrv, "peer")
	dst, err := net.ResolveUDPAddr("udp", ipv4Address(meshSrv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}

	// Oversized first: it must never be recorded.
	oversized := strings.Repeat("b", mesh.MaxMessageSize+1)
	if _, err := peer.conn.WriteToUDP([]byte(oversized), dst); err != nil {
		t.Fatalf("write oversized failed: %v", err)
	}
	// A valid binary message must be recorded.
	small := strings.Repeat("a", 100)
	peer.write(t, &envelope.Envelope{Type: envelope.MSG, Payload: []byte(small)})

	deadline := time.Now().Add(2 * time.Second)
	for {
		msgs := rec.snapshot()
		if len(msgs) > 0 {
			if len(msgs) != 1 || msgs[0] != small {
				t.Fatalf("expected only the small message, got %d messages",
					len(msgs))
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("small message was not recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestServerDropsNonBinaryDatagram verifies UDP datagrams that are not binary
// envelopes are ignored and never stored as chat.
func TestServerDropsNonBinaryDatagram(t *testing.T) {
	rec := &recordingStore{}
	meshSrv, _ := newServiceNode(t, "test", rec)
	go meshSrv.Serve()

	conn, err := net.Dial("udp", meshSrv.Conn.LocalAddr().String())
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer conn.Close()

	if err := meshSrv.Connect(conn.LocalAddr().String()); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	if _, err := conn.Write([]byte("not-an-envelope")); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	time.Sleep(100 * time.Millisecond)
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("non-binary datagram must not be stored: %q", got)
	}
}
