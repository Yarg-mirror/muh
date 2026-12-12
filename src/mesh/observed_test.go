package mesh

import (
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

func TestParseObservedEndpoint(t *testing.T) {
	valid := map[string]string{
		"203.0.113.9:54321":  "203.0.113.9:54321",
		"[2001:db8::1]:8080": "[2001:db8::1]:8080",
		"192.168.1.50:31001": "192.168.1.50:31001",
		"127.0.0.1:34568":    "127.0.0.1:34568",
	}
	for text, want := range valid {
		addr, ok := parseObservedEndpoint(text)
		if !ok || addr.String() != want {
			t.Fatalf("parseObservedEndpoint(%q) = (%v, %v), want (%s, true)",
				text, addr, ok, want)
		}
	}
	for _, text := range []string{
		"",
		"not-an-address",
		"localhost:34568",
		"203.0.113.9:0",
		"203.0.113.9",
		"0.0.0.0:34568",
		"224.0.0.1:34568",
		"255.255.255.255:34568",
	} {
		if addr, ok := parseObservedEndpoint(text); ok {
			t.Fatalf("parseObservedEndpoint(%q) = (%v, true), want invalid", text, addr)
		}
	}
}

func TestConsiderObservedEndpointAdoptsPublicLastWins(t *testing.T) {
	srv := fakeServer(newFakeConn())
	srv.considerObservedEndpoint("192.168.1.50:31001")
	srv.considerObservedEndpoint("127.0.0.1:34568")
	srv.considerObservedEndpoint("not-an-address")
	if srv.advertisedAddr() != nil {
		t.Fatalf("private/loopback/invalid adopted: %v", srv.advertisedAddr())
	}
	srv.considerObservedEndpoint("203.0.113.9:54321")
	adopted := srv.advertisedAddr()
	if adopted == nil || adopted.String() != "203.0.113.9:54321" {
		t.Fatalf("advertised = %v, want 203.0.113.9:54321", adopted)
	}
	srv.considerObservedEndpoint("198.51.100.7:40000")
	if got := srv.advertisedAddr(); got == nil || got.String() != "198.51.100.7:40000" {
		t.Fatalf("second public vu must win silently, advertised = %v", got)
	}
}

func TestConsiderObservedEndpointLockedIgnoresVu(t *testing.T) {
	srv := fakeServer(newFakeConn())
	if err := srv.SetLockedAdvertise("203.0.113.10:34568"); err != nil {
		t.Fatalf("SetLockedAdvertise: %v", err)
	}
	srv.considerObservedEndpoint("203.0.113.9:54321")
	if got := srv.advertisedAddr(); got == nil || got.String() != "203.0.113.10:34568" {
		t.Fatalf("locked advertised = %v, want UPnP endpoint kept", got)
	}
}

func TestHandlePingEncodesObserved(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "203.0.113.9:54321")
	env := envelope.New(envelope.PING)
	srv.handlePing(remote, env)
	writes := fc.writtenEnvelopes(t)
	if len(writes) != 1 || writes[0].Type != envelope.PONG {
		t.Fatalf("writes = %v, want single PONG", envelopeTypes(writes))
	}
	_, _, observed, err := envelope.DecodePong(writes[0].Payload)
	if err != nil {
		t.Fatalf("DecodePong: %v", err)
	}
	if observed != remote.String() {
		t.Fatalf("PONG observed = %q, want %q", observed, remote.String())
	}
}

func TestHandlePongAdoptsObserved(t *testing.T) {
	srv := fakeServer(newFakeConn())
	remote := mustUDPAddr(t, "127.0.0.1:9306")
	insertPeer(t, srv, remote.String(), &peer{connected: true, name: "bob"})
	payload, err := envelope.EncodePongObserved(time.Now().UTC(), 0, "203.0.113.9:54321")
	if err != nil {
		t.Fatalf("EncodePongObserved: %v", err)
	}
	env := envelope.New(envelope.PONG)
	env.Payload = payload
	srv.handlePong(remote, env)
	if got := srv.advertisedAddr(); got == nil || got.String() != "203.0.113.9:54321" {
		t.Fatalf("advertised after PONG vu = %v, want 203.0.113.9:54321", got)
	}
}

func helloEnv(t *testing.T, typ envelope.EnvelopeType, payload []byte) *envelope.Envelope {
	t.Helper()
	env := envelope.New(typ)
	env.Payload = payload
	return env
}

func decodeHelloBody(t *testing.T, env *envelope.Envelope) *envelope.HelloBody {
	t.Helper()
	body, err := envelope.DecodeHello(env.Payload)
	if err != nil {
		t.Fatalf("DecodeHello: %v", err)
	}
	return &body
}

func TestHandleHelloAckAdoptsObserved(t *testing.T) {
	srv := fakeServer(newFakeConn())
	remote := mustUDPAddr(t, "127.0.0.1:9307")
	peerIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate peer identity: %v", err)
	}
	payload, err := envelope.EncodeHelloObserved(
		ModeNode, "bob", 0, peerIdentity.PublicKey(), "203.0.113.9:54321")
	if err != nil {
		t.Fatalf("EncodeHelloObserved: %v", err)
	}
	env := helloEnv(t, envelope.HELLO_ACK, payload)
	srv.handleHelloAck(remote, env, decodeHelloBody(t, env))
	if got := srv.advertisedAddr(); got == nil || got.String() != "203.0.113.9:54321" {
		t.Fatalf("advertised after HELLO_ACK vu = %v, want 203.0.113.9:54321", got)
	}
}

func TestHandleHelloAckInvalidObservedKeepsHandshake(t *testing.T) {
	srv := fakeServer(newFakeConn())
	remote := mustUDPAddr(t, "127.0.0.1:9308")
	peerIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate peer identity: %v", err)
	}
	payload, err := envelope.EncodeHelloObserved(
		ModeNode, "bob", 0, peerIdentity.PublicKey(), "not-an-ip:1")
	if err != nil {
		t.Fatalf("EncodeHelloObserved: %v", err)
	}
	env := helloEnv(t, envelope.HELLO_ACK, payload)
	srv.handleHelloAck(remote, env, decodeHelloBody(t, env))
	if srv.advertisedAddr() != nil {
		t.Fatalf("invalid vu adopted: %v", srv.advertisedAddr())
	}
	found := false
	for _, info := range srv.PeerInfos() {
		if info.Name == "bob" {
			found = true
		}
	}
	if !found {
		t.Fatalf("invalid vu must not drop handshake, peers = %+v", srv.PeerInfos())
	}
}

func TestHandleHelloRepliesObservedInHelloAck(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	ownIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate own identity: %v", err)
	}
	srv.identity = ownIdentity
	remote := mustUDPAddr(t, "203.0.113.9:54321")
	peerIdentity, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate peer identity: %v", err)
	}
	payload, err := envelope.EncodeHelloObserved(ModeNode, "bob", 0, peerIdentity.PublicKey(), "")
	if err != nil {
		t.Fatalf("EncodeHello: %v", err)
	}
	env := helloEnv(t, envelope.HELLO, payload)
	srv.handleHello(remote, env, decodeHelloBody(t, env))
	for _, write := range fc.writtenEnvelopes(t) {
		if write.Type != envelope.HELLO_ACK {
			continue
		}
		body, err := envelope.DecodeHello(write.Payload)
		if err != nil {
			t.Fatalf("DecodeHello HELLO_ACK: %v", err)
		}
		if body.Observed != remote.String() {
			t.Fatalf("HELLO_ACK observed = %q, want %q", body.Observed, remote.String())
		}
		return
	}
	t.Fatalf("no HELLO_ACK written, writes = %v", envelopeTypes(fc.writtenEnvelopes(t)))
}
