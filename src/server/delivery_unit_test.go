package server

import (
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/store"
)

// fakeStore is a scripted Store for delivery branch tests.
type fakeStore struct {
	failErr     error
	failChanged bool
	failCalls   int
	deliverErr  error
	pending     []store.Message
	pendingErr  error
}

func (f *fakeStore) Record(_, _, _, _, _ string, _ []byte) (store.Message, bool, error) {
	return store.Message{}, true, nil
}

func (f *fakeStore) Deliver(string) error { return f.deliverErr }

func (f *fakeStore) Fail(string) (bool, error) {
	f.failCalls++
	return f.failChanged, f.failErr
}

func (f *fakeStore) Pending(_, _, _ string) ([]store.Message, error) {
	return f.pending, f.pendingErr
}

// fakeSink captures published events.
type fakeSink struct{ events []Event }

func (s *fakeSink) Publish(event Event) { s.events = append(s.events, event) }

func deliveryServer(fc *fakeConn, st *fakeStore, sink *fakeSink) *Server {
	srv := fakeServer(fc)
	srv.store = st
	srv.SetEventSink(sink)
	return srv
}

func TestMarkFailedBranches(t *testing.T) {
	seedRetry := func(srv *Server) {
		srv.retryMu.Lock()
		srv.retries["c1"] = &retryEntry{addr: mustUDPAddr(t, "127.0.0.1:9999"), data: []byte("x")}
		srv.retryMu.Unlock()
	}
	countRetries := func(srv *Server) int {
		srv.retryMu.Lock()
		defer srv.retryMu.Unlock()
		return len(srv.retries)
	}

	t.Run("store error publishes nothing and untracks", func(t *testing.T) {
		st := &fakeStore{failErr: errors.New("db boom")}
		sink := &fakeSink{}
		srv := deliveryServer(newFakeConn(), st, sink)
		seedRetry(srv)
		srv.markFailed("c1")
		if len(sink.events) != 0 {
			t.Fatalf("events = %+v, want none on store error", sink.events)
		}
		if countRetries(srv) != 0 {
			t.Fatal("retry entry not removed")
		}
	})
	t.Run("unchanged publishes nothing", func(t *testing.T) {
		st := &fakeStore{failChanged: false}
		sink := &fakeSink{}
		deliveryServer(newFakeConn(), st, sink).markFailed("c1")
		if len(sink.events) != 0 {
			t.Fatalf("events = %+v, want none when Fail reports no change (late ACK won)", sink.events)
		}
	})
	t.Run("changed publishes failure event", func(t *testing.T) {
		st := &fakeStore{failChanged: true}
		sink := &fakeSink{}
		deliveryServer(newFakeConn(), st, sink).markFailed("c1")
		if len(sink.events) != 1 || sink.events[0].Type != EventMessageFailed {
			t.Fatalf("events = %+v, want one EventMessageFailed", sink.events)
		}
		var payload ackPayload
		if err := json.Unmarshal(sink.events[0].Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Checksum != "c1" || payload.Delivered {
			t.Fatalf("payload = %+v, want c1/false", payload)
		}
	})
	t.Run("empty checksum is a no-op", func(t *testing.T) {
		st := &fakeStore{failChanged: true}
		deliveryServer(newFakeConn(), st, &fakeSink{}).markFailed("")
		if st.failCalls != 0 {
			t.Fatalf("store.Fail called %d times for empty checksum, want 0", st.failCalls)
		}
	})
}

func TestMarkDeliveredAndHandleMsgAckBranches(t *testing.T) {
	t.Run("store error publishes nothing", func(t *testing.T) {
		sink := &fakeSink{}
		srv := deliveryServer(newFakeConn(), &fakeStore{deliverErr: errors.New("db boom")}, sink)
		srv.markDelivered("c1")
		if len(sink.events) != 0 {
			t.Fatalf("events = %+v, want none on store error", sink.events)
		}
	})
	t.Run("valid ack publishes delivery", func(t *testing.T) {
		sink := &fakeSink{}
		srv := deliveryServer(newFakeConn(), &fakeStore{}, sink)
		ackBytes, err := envelope.EncodeAck(strings.Repeat("ab", 32))
		if err != nil {
			t.Fatal(err)
		}
		srv.handleMsgAck(&envelope.Envelope{Type: envelope.MSG_ACK, Payload: ackBytes})
		if len(sink.events) != 1 || sink.events[0].Type != EventMessageAck {
			t.Fatalf("events = %+v, want one EventMessageAck", sink.events)
		}
	})
	t.Run("garbage ack payload is dropped", func(t *testing.T) {
		sink := &fakeSink{}
		srv := deliveryServer(newFakeConn(), &fakeStore{}, sink)
		srv.handleMsgAck(&envelope.Envelope{Type: envelope.MSG_ACK, Payload: []byte("short")})
		if len(sink.events) != 0 {
			t.Fatalf("events = %+v, want none from garbage ack", sink.events)
		}
	})
}

func validPendingMessage(t *testing.T) store.Message {
	t.Helper()
	env := envelope.New(envelope.MSG)
	env.Payload = []byte("pending hello")
	env.SenderID = envelope.Fingerprint("127.0.0.1:9301")
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return store.Message{Checksum: env.Checksum, RawEnvelope: raw}
}

func TestResendPendingBranches(t *testing.T) {
	remote := mustUDPAddr(t, "127.0.0.1:9301")
	t.Run("store error writes nothing", func(t *testing.T) {
		fc := newFakeConn()
		srv := deliveryServer(fc, &fakeStore{pendingErr: errors.New("db boom")}, &fakeSink{})
		srv.resendPending(remote, "bob")
		if writes := fc.writtenEnvelopes(t); len(writes) != 0 {
			t.Fatalf("writes = %v, want none", envelopeTypes(writes))
		}
	})
	t.Run("invalid stored envelope writes nothing", func(t *testing.T) {
		fc := newFakeConn()
		st := &fakeStore{pending: []store.Message{{Checksum: "c1", RawEnvelope: []byte("garbage")}}}
		srv := deliveryServer(fc, st, &fakeSink{})
		srv.resendPending(remote, "bob")
		if writes := fc.writtenEnvelopes(t); len(writes) != 0 {
			t.Fatalf("writes = %v, want none for invalid envelope", envelopeTypes(writes))
		}
	})
	t.Run("valid pending resends and tracks retry", func(t *testing.T) {
		fc := newFakeConn()
		st := &fakeStore{pending: []store.Message{validPendingMessage(t)}}
		srv := deliveryServer(fc, st, &fakeSink{})
		srv.resendPending(remote, "bob")
		if writes := fc.writtenEnvelopes(t); len(writes) != 1 || writes[0].Type != envelope.MSG {
			t.Fatalf("writes = %v, want [MSG]", envelopeTypes(writes))
		}
		srv.retryMu.Lock()
		tracked := len(srv.retries)
		srv.retryMu.Unlock()
		if tracked != 1 {
			t.Fatalf("tracked retries = %d, want 1", tracked)
		}
	})
	t.Run("write failure untracks retry", func(t *testing.T) {
		fc := newFakeConn()
		fc.writeErr = errors.New("write boom")
		st := &fakeStore{pending: []store.Message{validPendingMessage(t)}}
		srv := deliveryServer(fc, st, &fakeSink{})
		srv.resendPending(remote, "bob")
		srv.retryMu.Lock()
		tracked := len(srv.retries)
		srv.retryMu.Unlock()
		if tracked != 0 {
			t.Fatalf("tracked retries = %d, want 0 after write failure", tracked)
		}
	})
}

func TestValidatePendingEnvelopeTable(t *testing.T) {
	srv := fakeServer(newFakeConn())
	valid := validPendingMessage(t)
	cases := map[string]struct {
		raw      []byte
		checksum string
		wantErr  string
	}{
		"empty":      {nil, "c1", "empty raw envelope"},
		"garbage":    {[]byte("garbage"), "c1", "decode envelope"},
		"wrong type": {buildPacket(t, envelope.PING, nil, mustUDPAddr(t, "127.0.0.1:9301")), "", "mismatch"},
		"wrong sum":  {valid.RawEnvelope, "deadbeef", "mismatch"},
		"valid":      {valid.RawEnvelope, valid.Checksum, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := srv.validatePendingEnvelope(tc.raw, tc.checksum)
			if tc.wantErr == "" && err != nil {
				t.Fatalf("error = %v, want nil", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
	t.Run("tampered payload fails binary validation", func(t *testing.T) {
		raw := append([]byte(nil), valid.RawEnvelope...)
		raw[len(raw)-1] ^= 0xFF
		if err := srv.validatePendingEnvelope(raw, valid.Checksum); err == nil ||
			!strings.Contains(err.Error(), "binary validation") {
			t.Fatalf("error = %v, want binary validation failure", err)
		}
	})
}

func TestSortSharedPeersOrderAndCap(t *testing.T) {
	a := mustUDPAddr(t, "127.0.0.1:8001")
	b := mustUDPAddr(t, "127.0.0.1:8002")
	c := mustUDPAddr(t, "127.0.0.1:8003")
	entries := []sharedPeerEntry{{addr: c, count: 1}, {addr: b, count: 3}, {addr: a, count: 3}}
	desc := sortSharedPeers(append([]sharedPeerEntry(nil), entries...), false)
	if len(desc) != 3 || desc[0] != a || desc[1] != b || desc[2] != c {
		t.Fatalf("desc = %v, want [a b c] (count desc, addr tiebreak)", desc)
	}
	asc := sortSharedPeers(append([]sharedPeerEntry(nil), entries...), true)
	if len(asc) != 3 || asc[0] != c || asc[1] != a || asc[2] != b {
		t.Fatalf("asc = %v, want [c a b]", asc)
	}
	many := make([]sharedPeerEntry, 60)
	for i := range many {
		many[i] = sharedPeerEntry{addr: mustUDPAddr(t, "127.0.0.1:81"+string(rune('0'+i%10))+string(rune('0'+i/10))), count: i}
	}
	if got := sortSharedPeers(many, false); len(got) != envelope.MaxSharedPeers {
		t.Fatalf("capped len = %d, want %d", len(got), envelope.MaxSharedPeers)
	}
}

func TestPingRecipientFallback(t *testing.T) {
	if got := pingRecipient("1.1.1.1:1", &peer{name: "bob"}); got != "bob" {
		t.Fatalf("named recipient = %q, want bob", got)
	}
	if got := pingRecipient("1.1.1.1:1", &peer{}); got != "1.1.1.1:1" {
		t.Fatalf("anonymous recipient = %q, want key fallback", got)
	}
}

func TestIsSelfBranches(t *testing.T) {
	fc := newFakeConn() // local 127.0.0.1:34568 (specified)
	srv := fakeServer(fc)
	if !srv.isSelf(mustUDPAddr(t, "127.0.0.1:34568")) {
		t.Fatal("specified loopback same endpoint: isSelf = false, want true")
	}
	if srv.isSelf(mustUDPAddr(t, "127.0.0.2:34568")) {
		t.Fatal("specified loopback different IP: isSelf = true, want false")
	}
	if srv.isSelf(mustUDPAddr(t, "127.0.0.1:9999")) {
		t.Fatal("different port: isSelf = true, want false")
	}
	// Wildcard listener: loopback targets are self; others via routing lookup.
	fc.local = &net.UDPAddr{Port: 34568}
	if !srv.isSelf(mustUDPAddr(t, "127.0.0.1:34568")) {
		t.Fatal("wildcard + loopback: isSelf = false, want true")
	}
}

func TestHandleEndpointQueryBranches(t *testing.T) {
	fc := newFakeConn()
	srv := fakeServer(fc)
	remote := mustUDPAddr(t, "127.0.0.1:9401")
	var nonce [envelope.EndpointNonceSize]byte
	copy(nonce[:], "0123456789abcdef")
	payload := envelope.EncodeEndpointQuery(nonce)
	srv.handleEndpointQuery(remote, &envelope.Envelope{Type: envelope.ENDPOINT_QUERY, Payload: payload})
	writes := fc.writtenEnvelopes(t)
	if len(writes) != 1 || writes[0].Type != envelope.ENDPOINT_REPLY {
		t.Fatalf("writes = %v, want [ENDPOINT_REPLY]", envelopeTypes(writes))
	}
	gotNonce, observed, err := envelope.DecodeEndpointReply(writes[0].Payload)
	if err != nil || gotNonce != nonce || observed != remote.String() {
		t.Fatalf("reply nonce/observed = %v %q err=%v, want nonce + %s", gotNonce, observed, err, remote)
	}
}
