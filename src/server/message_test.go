package server_test

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/server"
)

func TestSendMsgRecordsLocalSender(t *testing.T) {
	rec := &senderRecorder{}
	srv, err := server.New(0, rec, "alice", server.ModeNode)
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	defer srv.Close()

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()

	addr := peer.LocalAddr().String()
	if err := srv.Connect(addr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := srv.SendMsg(addr, "hello"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got := rec.getSender(); got != "alice" {
		t.Fatalf("recorded sender = %q, want alice", got)
	}
}

func TestSendMsgRejectsInvalidUTF8(t *testing.T) {
	rec := &recordingRecorder{}
	srv, err := server.New(0, rec, "alice", server.ModeNode)
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	defer srv.Close()

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()

	addr := peer.LocalAddr().String()
	if err := srv.Connect(addr); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := srv.SendMsg(addr, string([]byte{0xff})); err == nil {
		t.Fatal("SendMsg accepted invalid UTF-8")
	}
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("invalid message was recorded: %q", got)
	}
}

// TestServerRecordsControlLikeChat verifies chat bodies equal to control
// words are stored like any other message.
func TestServerRecordsControlLikeChat(t *testing.T) {
	rec := &recordingRecorder{}
	srv, err := server.New(0, rec, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer failed: %v", err)
	}
	defer peer.Close()

	addr := peer.LocalAddr().String()
	if err := srv.Connect(addr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	for _, msg := range []string{"ping", "pong"} {
		if err := srv.SendMsg(addr, msg); err != nil {
			t.Fatalf("SendMsg(%q) failed: %v", msg, err)
		}
	}

	msgs := rec.snapshot()
	if len(msgs) != 2 || msgs[0] != "ping" || msgs[1] != "pong" {
		t.Fatalf("control-like chat messages not recorded: %q", msgs)
	}
}

func TestServerDropsInvalidUTF8Message(t *testing.T) {
	rec := &recordingRecorder{}
	srv, err := server.New(0, rec, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, address := handshakePeerConn(t, srv, "peer", 0)
	waitPeerInfo(t, srv, "peer", server.ModeNode)
	dst, err := net.ResolveUDPAddr("udp", serverAddress(srv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}

	invalid := &envelope.Envelope{
		Type:    envelope.MSG,
		Payload: []byte{0xff, 0xfe},
	}
	invalid.SenderID = envelope.Fingerprint(address)
	data, err := invalid.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal invalid message: %v", err)
	}
	if _, err := conn.WriteToUDP(data, dst); err != nil {
		t.Fatalf("write invalid message: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("invalid UTF-8 message was recorded: %q", got)
	}

	valid := &envelope.Envelope{Type: envelope.MSG, Payload: []byte("ok")}
	valid.SenderID = envelope.Fingerprint(address)
	data, err = valid.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal valid message: %v", err)
	}
	if _, err := conn.WriteToUDP(data, dst); err != nil {
		t.Fatalf("write valid message: %v", err)
	}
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
	rec := &recordingRecorder{}
	srv, err := server.New(0, rec, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, address := handshakePeerConn(t, srv, "peer", 0)
	waitPeerInfo(t, srv, "peer", server.ModeNode)
	dst, err := net.ResolveUDPAddr("udp", serverAddress(srv))
	if err != nil {
		t.Fatalf("resolve server: %v", err)
	}

	// Oversized first: it must never be recorded.
	oversized := strings.Repeat("b", server.MaxMessageSize+1)
	if _, err := conn.WriteToUDP([]byte(oversized), dst); err != nil {
		t.Fatalf("write oversized failed: %v", err)
	}
	// A valid binary message must be recorded.
	small := strings.Repeat("a", 100)
	msg := &envelope.Envelope{Type: envelope.MSG, Payload: []byte(small)}
	msg.SenderID = envelope.Fingerprint(address)
	data, err := msg.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal small message: %v", err)
	}
	if _, err := conn.WriteToUDP(data, dst); err != nil {
		t.Fatalf("write small failed: %v", err)
	}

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
	rec := &recordingRecorder{}
	srv, err := server.New(0, rec, "test", server.ModeNode)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer srv.Close()
	go srv.Serve()

	conn, err := net.Dial("udp", srv.Conn.LocalAddr().String())
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer conn.Close()

	if err := srv.Connect(conn.LocalAddr().String()); err != nil {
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
