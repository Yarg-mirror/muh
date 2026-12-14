package messaging

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func TestMarkFailedBranches(t *testing.T) {
	seedRetry := func(service *Service) {
		service.retryMu.Lock()
		service.retries["c1"] = &retryEntry{addr: mustUDPAddr(t, "127.0.0.1:9999"), data: []byte("x")}
		service.retryMu.Unlock()
	}
	countRetries := func(service *Service) int {
		service.retryMu.Lock()
		defer service.retryMu.Unlock()
		return len(service.retries)
	}

	t.Run("store error publishes nothing and untracks", func(t *testing.T) {
		st := &fakeStore{failErr: errors.New("db boom")}
		sink := &fakeSink{}
		service := bareService(newFakeConn(), st, sink)
		seedRetry(service)
		service.markFailed("c1")
		if len(sink.events) != 0 {
			t.Fatalf("events = %+v, want none on store error", sink.events)
		}
		if countRetries(service) != 0 {
			t.Fatal("retry entry not removed")
		}
	})
	t.Run("unchanged publishes nothing", func(t *testing.T) {
		st := &fakeStore{failChanged: false}
		sink := &fakeSink{}
		bareService(newFakeConn(), st, sink).markFailed("c1")
		if len(sink.events) != 0 {
			t.Fatalf("events = %+v, want none when Fail reports no change (late ACK won)", sink.events)
		}
	})
	t.Run("changed publishes failure event", func(t *testing.T) {
		st := &fakeStore{failChanged: true}
		sink := &fakeSink{}
		bareService(newFakeConn(), st, sink).markFailed("c1")
		if len(sink.events) != 1 || sink.events[0].Type != mesh.EventMessageFailed {
			t.Fatalf("events = %+v, want one EventMessageFailed", sink.events)
		}
		var payload ackPayload
		if err := json.Unmarshal(sink.events[0].Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Checksum != "c1" {
			t.Fatalf("payload = %+v, want c1", payload)
		}
	})
	t.Run("empty checksum is a no-op", func(t *testing.T) {
		st := &fakeStore{failChanged: true}
		bareService(newFakeConn(), st, &fakeSink{}).markFailed("")
		if st.failCalls != 0 {
			t.Fatalf("store.Fail called %d times for empty checksum, want 0", st.failCalls)
		}
	})
}

func TestMarkDeliveredAndHandleMsgAckBranches(t *testing.T) {
	t.Run("store error publishes nothing", func(t *testing.T) {
		sink := &fakeSink{}
		service := bareService(newFakeConn(), &fakeStore{deliverErr: errors.New("db boom")}, sink)
		service.markDelivered("c1")
		if len(sink.events) != 0 {
			t.Fatalf("events = %+v, want none on store error", sink.events)
		}
	})
	t.Run("valid ack publishes delivery", func(t *testing.T) {
		sink := &fakeSink{}
		service := bareService(newFakeConn(), &fakeStore{}, sink)
		ackSum, err := envelope.ParseChecksumHex(strings.Repeat("ab", 32))
		if err != nil {
			t.Fatal(err)
		}
		ackBytes := envelope.EncodeAck(ackSum)
		service.handleMsgAck(&envelope.Envelope{Type: envelope.MSG_ACK, Payload: ackBytes})
		if len(sink.events) != 1 || sink.events[0].Type != mesh.EventMessageAck {
			t.Fatalf("events = %+v, want one EventMessageAck", sink.events)
		}
	})
	t.Run("garbage ack payload is dropped", func(t *testing.T) {
		sink := &fakeSink{}
		service := bareService(newFakeConn(), &fakeStore{}, sink)
		service.handleMsgAck(&envelope.Envelope{Type: envelope.MSG_ACK, Payload: []byte("short")})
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
	signer, err := mesh.New(0, "signer", mesh.ModeNode)
	if err != nil {
		t.Fatal(err)
	}
	defer signer.Close()
	raw, err := signer.EncodeEnvelope(nil, env)
	if err != nil {
		t.Fatal(err)
	}
	return store.Message{Checksum: env.Checksum.Hex(), RawEnvelope: raw}
}

func TestResendPendingBranches(t *testing.T) {
	remote := mustUDPAddr(t, "127.0.0.1:9301")
	t.Run("store error writes nothing", func(t *testing.T) {
		fc := newFakeConn()
		service := bareService(fc, &fakeStore{pendingErr: errors.New("db boom")}, &fakeSink{})
		service.resendPending(remote, "bob", "fp-bob")
		if writes := fc.writtenEnvelopes(t); len(writes) != 0 {
			t.Fatalf("writes = %v, want none", envelopeTypes(writes))
		}
	})
	t.Run("invalid stored envelope writes nothing", func(t *testing.T) {
		fc := newFakeConn()
		st := &fakeStore{pending: []store.Message{{Checksum: "c1", RawEnvelope: []byte("garbage")}}}
		service := bareService(fc, st, &fakeSink{})
		service.resendPending(remote, "bob", "fp-bob")
		if writes := fc.writtenEnvelopes(t); len(writes) != 0 {
			t.Fatalf("writes = %v, want none for invalid envelope", envelopeTypes(writes))
		}
	})
	t.Run("valid pending resends and tracks retry", func(t *testing.T) {
		fc := newFakeConn()
		st := &fakeStore{pending: []store.Message{validPendingMessage(t)}}
		service := bareService(fc, st, &fakeSink{})
		service.resendPending(remote, "bob", "fp-bob")
		if writes := fc.writtenEnvelopes(t); len(writes) != 1 || writes[0].Type != envelope.MSG {
			t.Fatalf("writes = %v, want [MSG]", envelopeTypes(writes))
		}
		service.retryMu.Lock()
		tracked := len(service.retries)
		service.retryMu.Unlock()
		if tracked != 1 {
			t.Fatalf("tracked retries = %d, want 1", tracked)
		}
	})
	t.Run("write failure untracks retry", func(t *testing.T) {
		fc := newFakeConn()
		fc.writeErr = errors.New("write boom")
		st := &fakeStore{pending: []store.Message{validPendingMessage(t)}}
		service := bareService(fc, st, &fakeSink{})
		service.resendPending(remote, "bob", "fp-bob")
		service.retryMu.Lock()
		tracked := len(service.retries)
		service.retryMu.Unlock()
		if tracked != 0 {
			t.Fatalf("tracked retries = %d, want 0 after write failure", tracked)
		}
	})
}

func TestValidatePendingEnvelopeTable(t *testing.T) {
	service := bareService(newFakeConn(), nil, nil)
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
			err := service.validatePendingEnvelope(tc.raw, tc.checksum)
			if tc.wantErr == "" && err != nil {
				t.Fatalf("error = %v, want nil", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
	t.Run("tampered payload fails binary validation", func(t *testing.T) {
		env := envelope.New(envelope.MSG)
		env.Payload = []byte("pending hello")
		raw, err := env.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		raw[len(raw)-1] ^= 0xFF
		if err := service.validatePendingEnvelope(raw, env.Checksum.Hex()); err == nil ||
			!strings.Contains(err.Error(), "binary validation") {
			t.Fatalf("error = %v, want binary validation failure", err)
		}
	})
}
