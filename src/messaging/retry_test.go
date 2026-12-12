package messaging

import (
	"bytes"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/mesh"
)

type retryEventSink struct {
	events []mesh.Event
}

func (s *retryEventSink) Publish(event mesh.Event) {
	s.events = append(s.events, event)
}

// retryService builds a service over real sockets, without the mesh loop.
func retryService(conn *net.UDPConn, sink mesh.EventSink) *Service {
	meshSrv := &mesh.Server{Conn: conn}
	if sink != nil {
		meshSrv.SetEventSink(sink)
	}
	return &Service{mesh: meshSrv, mode: wiringStoreless, retries: make(map[string]*retryEntry)}
}

func TestRetryResendsThenFails(t *testing.T) {
	serverConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen server: %v", err)
	}
	defer serverConn.Close()
	peerConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peerConn.Close()

	sink := &retryEventSink{}
	service := retryService(serverConn, sink)
	remote := peerConn.LocalAddr().(*net.UDPAddr)
	data := []byte("retry payload")
	service.trackRetry("sum", remote, data)

	firstRetryAt := time.Now().Add(3 * time.Second)
	service.retryDue(firstRetryAt)
	readRetryPacket(t, peerConn, data)
	assertRetryAttempt(t, service, 1)

	secondRetryAt := firstRetryAt.Add(5 * time.Second)
	service.retryDue(secondRetryAt)
	readRetryPacket(t, peerConn, data)
	assertRetryAttempt(t, service, 2)

	thirdRetryAt := secondRetryAt.Add(9 * time.Second)
	service.retryDue(thirdRetryAt)
	readRetryPacket(t, peerConn, data)
	assertRetryAttempt(t, service, retryMaxAttempts)

	// One grace tick after the last retry declares the delivery failed.
	service.retryDue(thirdRetryAt.Add(3 * time.Second))
	expectNoRetryPacket(t, peerConn)
	service.retryMu.Lock()
	_, exists := service.retries["sum"]
	service.retryMu.Unlock()
	if exists {
		t.Fatal("exhausted retry entry must be removed")
	}
	if len(sink.events) != 1 || sink.events[0].Type != mesh.EventMessageFailed {
		t.Fatalf("failure event = %+v, want %s", sink.events, mesh.EventMessageFailed)
	}
	var payload ackPayload
	if err := json.Unmarshal(sink.events[0].Data, &payload); err != nil {
		t.Fatalf("decode failure payload: %v", err)
	}
	if payload.Checksum != "sum" || payload.Delivered {
		t.Fatalf("failure payload = %+v", payload)
	}
}

func TestRetryStopsOnAck(t *testing.T) {
	serverConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen server: %v", err)
	}
	defer serverConn.Close()
	peerConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peerConn.Close()

	service := retryService(serverConn, nil)
	service.trackRetry("ack", peerConn.LocalAddr().(*net.UDPAddr), []byte("ack payload"))
	service.markDelivered("ack")
	service.retryDue(time.Now().Add(3 * time.Second))
	expectNoRetryPacket(t, peerConn)
}

func assertRetryAttempt(t *testing.T, service *Service, want int) {
	t.Helper()
	service.retryMu.Lock()
	defer service.retryMu.Unlock()
	entry, ok := service.retries["sum"]
	if !ok {
		t.Fatalf("retry entry missing after attempt %d", want)
	}
	if entry.attempts != want {
		t.Fatalf("attempts = %d, want %d", entry.attempts, want)
	}
}

func readRetryPacket(t *testing.T, conn *net.UDPConn, want []byte) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	buf := make([]byte, 2048)
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("read retry: %v", err)
	}
	if !bytes.Equal(buf[:n], want) {
		t.Fatalf("retry payload = %q, want %q", buf[:n], want)
	}
	conn.SetReadDeadline(time.Time{})
}

func expectNoRetryPacket(t *testing.T, conn *net.UDPConn) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	buf := make([]byte, 2048)
	if _, _, err := conn.ReadFromUDP(buf); err == nil {
		t.Fatal("unexpected retry packet")
	}
	conn.SetReadDeadline(time.Time{})
}
