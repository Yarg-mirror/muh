package messaging

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/mesh"
)

func TestSendMsgErrors(t *testing.T) {
	meshSrv, service := newServiceNode(t, "alice", nil)
	_ = meshSrv

	if err := service.SendMsg("not-a-peer", "hello"); !errors.Is(err, mesh.ErrInvalidPeerAddress) {
		t.Fatalf("invalid address = %v, want ErrInvalidPeerAddress", err)
	}
	if err := service.SendMsg("127.0.0.1:59999", "hello"); !errors.Is(err, mesh.ErrPeerNotFound) {
		t.Fatalf("unknown peer = %v, want ErrPeerNotFound", err)
	}
}

func TestSendMsgRejectsEnvelopeTooLarge(t *testing.T) {
	rec := &recordingStore{}
	meshSrv, service := newServiceNode(t, "alice", rec)

	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen peer: %v", err)
	}
	defer peer.Close()
	address := peer.LocalAddr().String()
	if err := meshSrv.Connect(address); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	if err := service.SendMsg(address, strings.Repeat("<", 1200)); err == nil {
		t.Fatal("oversized serialized envelope must be rejected")
	}
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("oversized message must not be recorded: %q", got)
	}

	if err := service.SendMsg(address, strings.Repeat("a", 1000)); err != nil {
		t.Fatalf("1000 ASCII bytes should fit: %v", err)
	}
	if got := rec.snapshot(); len(got) != 1 || got[0] != strings.Repeat("a", 1000) {
		t.Fatalf("valid message not recorded: %d bytes", len(got))
	}
}

func TestSendMsgSignedSizeBoundary(t *testing.T) {
	aliceStore := openEmissionStore(t, "alice.db")
	bravoStore := openEmissionStore(t, "bravo.db")
	aliceMesh, alice := newServiceNode(t, "alice", aliceStore)
	bravoMesh, _ := newServiceNode(t, "bravo", bravoStore)
	go aliceMesh.Serve()
	go bravoMesh.Serve()
	if err := aliceMesh.Connect(ipv4Address(bravoMesh)); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	broAddr := waitPeerInfo(t, aliceMesh, "bravo").Address
	seedContact(t, aliceStore, mesh.FingerprintHex(bravoMesh.OwnPublicKey()), "accepted")

	if err := alice.SendMsg(broAddr, strings.Repeat("a", 1086)); err != nil {
		t.Fatalf("1086-byte message must fit a signed envelope: %v", err)
	}
	err := alice.SendMsg(broAddr, strings.Repeat("a", 1087))
	if !errors.Is(err, mesh.ErrMessageTooLarge) {
		t.Fatalf("1087-byte message error = %v, want ErrMessageTooLarge", err)
	}
}

func TestClaimDueRetryBackoffAndExhaustion(t *testing.T) {
	service := bareService(newFakeConn(), nil, nil)
	now := time.Unix(1_700_000_000, 0)
	addr := mustUDPAddr(t, "127.0.0.1:9999")
	service.retryMu.Lock()
	service.retries["c1"] = &retryEntry{addr: addr, data: []byte("x"), nextAt: now.Add(time.Second)}
	service.retryMu.Unlock()

	if _, ok := service.claimDueRetry("c1", now); ok {
		t.Fatal("claim before due = ok, want not ok")
	}
	claim, ok := service.claimDueRetry("c1", now.Add(2*time.Second))
	if !ok || claim.failed || claim.attempt != 1 {
		t.Fatalf("first claim = %+v ok=%v, want attempt 1", claim, ok)
	}
	service.retryMu.Lock()
	nextAt := service.retries["c1"].nextAt
	service.retryMu.Unlock()
	if want := now.Add(2 * time.Second).Add(retryBackoff(1)); !nextAt.Equal(want) {
		t.Fatalf("nextAt after attempt1 = %v, want %v", nextAt, want)
	}
	// Exhaustion: attempts already at max and due -> failed + deleted.
	service.retryMu.Lock()
	service.retries["c1"].attempts = retryMaxAttempts
	service.retries["c1"].nextAt = now
	service.retryMu.Unlock()
	claim, ok = service.claimDueRetry("c1", now)
	if !ok || !claim.failed {
		t.Fatalf("exhausted claim = %+v ok=%v, want failed", claim, ok)
	}
	service.retryMu.Lock()
	_, stillThere := service.retries["c1"]
	service.retryMu.Unlock()
	if stillThere {
		t.Fatal("exhausted retry entry still present")
	}
	if _, ok := service.claimDueRetry("missing", now); ok {
		t.Fatal("claim missing = ok, want not ok")
	}
}

func TestSendPreparedMessageWriteFailureUntracksRetry(t *testing.T) {
	fc := newFakeConn()
	fc.writeErr = errors.New("write boom")
	service := bareService(fc, nil, nil)
	env := envelope.New(envelope.MSG)
	env.Payload = []byte("hi")
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := service.sendPreparedMessage(mustUDPAddr(t, "127.0.0.1:9305"), env, data); err == nil {
		t.Fatal("send with failing conn = nil, want error")
	}
	service.retryMu.Lock()
	retries := len(service.retries)
	service.retryMu.Unlock()
	if retries != 0 {
		t.Fatalf("retries after failed send = %d, want 0 (untracked on error)", retries)
	}
}
