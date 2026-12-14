package messaging

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
)

// TestRecordFailedSendStoresSignedEnvelope pins the revival
// invariant: a message recorded by the offline fingerprint path
// must carry a signed wire envelope, or the receiver's signature
// gate rejects the resend at the next handshake.
func TestRecordFailedSendStoresSignedEnvelope(t *testing.T) {
	fake := &fakeStore{}
	meshSrv, err := mesh.New(0, "test-signer", mesh.ModeNode)
	if err != nil {
		t.Fatalf("New mesh server: %v", err)
	}
	defer meshSrv.Close()
	svc := bareService(newFakeConn(), fake, nil)
	svc.mesh = meshSrv

	fingerprint := identity.FingerprintOf(
		ed25519.PublicKey(bytes.Repeat([]byte{7}, ed25519.PublicKeySize)))
	svc.recordFailedSend(fingerprint.Hex(), fingerprint, "queued offline")

	if len(fake.recordedRaws) != 1 {
		t.Fatalf("recorded raws = %d, want 1", len(fake.recordedRaws))
	}
	stored, err := mesh.DecodeEnvelope(fake.recordedRaws[0])
	if err != nil {
		t.Fatalf("decode stored raw: %v", err)
	}
	if stored.Flags&envelope.FlagsSigned == 0 {
		t.Fatalf("stored raw is unsigned; revival resend would be rejected")
	}
}

// TestRecordFailedSendReturnsStoreError pins the queued promise:
// when the store write fails, the caller must see the error
// instead of a queued claim for a message that was never stored.
func TestRecordFailedSendReturnsStoreError(t *testing.T) {
	fake := &fakeStore{recordErr: errors.New("store unavailable")}
	meshSrv, err := mesh.New(0, "test-signer", mesh.ModeNode)
	if err != nil {
		t.Fatalf("New mesh server: %v", err)
	}
	defer meshSrv.Close()
	svc := bareService(newFakeConn(), fake, nil)
	svc.mesh = meshSrv

	fingerprint := identity.FingerprintOf(
		ed25519.PublicKey(bytes.Repeat([]byte{7}, ed25519.PublicKeySize)))
	if err := svc.recordFailedSend(fingerprint.Hex(), fingerprint, "x"); err == nil {
		t.Fatalf("recordFailedSend with failing store returned nil error")
	}
}

// TestValidatePendingEnvelopeRejectsUnsigned mirrors the receiver
// gate locally: an unsigned stored envelope must be refused at
// validation, not silently dropped by the peer.
func TestValidatePendingEnvelopeRejectsUnsigned(t *testing.T) {
	svc := bareService(newFakeConn(), &fakeStore{}, nil)
	env := envelope.New(envelope.MSG)
	env.Payload = []byte("hello")
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal unsigned envelope: %v", err)
	}
	if err := svc.validatePendingEnvelope(raw, env.Checksum.Hex()); err == nil {
		t.Fatalf("unsigned envelope accepted by validatePendingEnvelope")
	}
}
