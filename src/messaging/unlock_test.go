package messaging

import (
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/store"
)

// unlockWithPassphrase creates an identity with a real passphrase in a
// fresh locked service. It resets the 1 s attempt delay between calls.
func unlockWithPassphrase(t *testing.T, srv *Service, pass string) {
	t.Helper()
	srv.userMu.Lock()
	srv.lastAttempt = srv.lastAttempt.Add(-2 * unlockMinDelay)
	srv.userMu.Unlock()
	if err := srv.Unlock([]byte(pass), false); err != nil {
		t.Fatalf("Unlock(%q): %v", pass, err)
	}
}

func resetUnlockAttempt(t *testing.T, srv *Service) {
	t.Helper()
	srv.userMu.Lock()
	srv.lastAttempt = srv.lastAttempt.Add(-2 * unlockMinDelay)
	srv.userMu.Unlock()
}

// T4.11: three wrong passphrases terminate via fatalf (stubbed).
func TestUnlockWrongPassphraseThreeTimesExits(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	unlockWithPassphrase(t, srv, "correct")
	// Reset to locked with the encrypted row still present.
	srv.userMu.Lock()
	srv.userIdentity = nil
	srv.userMu.Unlock()

	var exitCalls int
	oldExit := fatalExit
	fatalExit = func(int) { exitCalls++ }
	defer func() { fatalExit = oldExit }()

	for idx := 0; idx < maxUnlockAttempts; idx++ {
		resetUnlockAttempt(t, srv)
		err := srv.Unlock([]byte("wrong"), false)
		if !errors.Is(err, identity.ErrWrongPassphrase) {
			t.Fatalf("attempt %d error = %v, want ErrWrongPassphrase", idx+1, err)
		}
	}
	if exitCalls != 1 {
		t.Fatalf("fatalExit calls = %d, want 1", exitCalls)
	}
}

// T4.11: an empty passphrase without noPassphrase is rejected.
func TestUnlockEmptyPassphraseRejected(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	if err := srv.Unlock(nil, false); !errors.Is(err, ErrEmptyPassphrase) {
		t.Fatalf("Unlock(empty) = %v, want ErrEmptyPassphrase", err)
	}
}

// T4.11: two spaced attempts under the 1 s delay -> ErrUnlockTooSoon.
func TestUnlockTooSoon(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	unlockWithPassphrase(t, srv, "depart")
	// locked again with an identity row, and record a fresh attempt time
	// explicitly: the unlock above can last longer than unlockMinDelay
	// when PBKDF2 runs under -race.
	srv.userMu.Lock()
	srv.userIdentity = nil
	srv.lastAttempt = time.Now()
	srv.userMu.Unlock()
	if err := srv.Unlock([]byte("depart"), false); !errors.Is(err, ErrUnlockTooSoon) {
		t.Fatalf("immediate second Unlock = %v, want ErrUnlockTooSoon", err)
	}
}

// T4.11: a corrupt row (seed ≠ stored checksum) is an explicit error,
// never a fatalf.
func TestUnlockCorruptChecksumErrors(t *testing.T) {
	srv, st := newIdentityTestService(t)
	unlockWithPassphrase(t, srv, "ok")
	row, _, _ := st.GetIdentityRow()
	row.Pubkey = ed25519.PublicKey(make([]byte, ed25519.PublicKeySize))
	if err := st.UpsertIdentityRow(row); err != nil {
		t.Fatalf("upsert corrupt row: %v", err)
	}
	srv.userMu.Lock()
	srv.userIdentity = nil
	srv.userMu.Unlock()

	oldExit := fatalExit
	fatalExit = func(int) { t.Fatal("fatalf must not be called on corrupt row") }
	defer func() { fatalExit = oldExit }()

	resetUnlockAttempt(t, srv)
	err := srv.Unlock([]byte("ok"), false)
	if err == nil || errors.Is(err, identity.ErrWrongPassphrase) {
		t.Fatalf("corrupt checksum error = %v, want explicit checksum error", err)
	}
}

// T4.11: two concurrent unlocks: one wins, the other is refused.
func TestUnlockConcurrentOnlyOneWins(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	var wg sync.WaitGroup
	results := make([]error, 2)
	for idx := range results {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = srv.Unlock([]byte("pw"), false)
		}(idx)
	}
	wg.Wait()
	success := 0
	for _, err := range results {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("concurrent unlock successes = %d, want 1 (errors %v)", success, results)
	}
}

// T4.11: OfferContact refused while locked.
func TestOfferContactLocked(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	if err := srv.OfferContact("00112233445566778899aabbccddeeff"); !errors.Is(err, ErrUserLocked) {
		t.Fatalf("OfferContact locked = %v, want ErrUserLocked", err)
	}
}

// T4.11: emissionGate returns ErrUserLocked while locked.
func TestEmissionGateLocked(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	if err := srv.emissionGate("00112233445566778899aabbccddeeff"); !errors.Is(err, ErrUserLocked) {
		t.Fatalf("emissionGate locked = %v, want ErrUserLocked", err)
	}
}

// T4.11: resendPending is a no-op while locked (no write, no fail).
func TestResendPendingLockedNoop(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "id.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	conn := newFakeConn()
	fake := &fakeStore{pending: []store.Message{{Checksum: "c1"}}}
	service := bareService(conn, fake, nil)
	service.contacts = st
	service.mode = wiringFull
	service.lockedMode = true
	remote := mustUDPAddr(t, "127.0.0.1:9301")
	service.resendPending(remote, "bob", "fp-bob")
	if len(conn.writes) != 0 || fake.failCalls != 0 {
		t.Fatalf("locked resendPending wrote=%d fail=%d, want 0/0", len(conn.writes), fake.failCalls)
	}
}

// T4.11: unbound peer resolution keeps the transport fingerprint
// (bound resolution is covered end-to-end by the 10-node harness).
func TestResolveLearnedContactIDUnboundFallback(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	remote := mustUDPAddr(t, "127.0.0.1:9399")
	got := srv.resolveLearnedContactID(remote, "transport-fp")
	if got != "transport-fp" {
		t.Fatalf("unbound resolve = %q, want transport-fp", got)
	}
}

// Unlock sur un service déjà déverrouillé -> ErrInvalidContactState (409).
func TestUnlockAlreadyUnlockedReturnsInvalidState(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	unlockWithPassphrase(t, srv, "pw")
	if err := srv.Unlock([]byte("pw"), false); !errors.Is(err, ErrInvalidContactState) {
		t.Fatalf("Unlock while unlocked = %v, want ErrInvalidContactState", err)
	}
}

// peerBound rejoue les messages en attente d'un contact accepté pour le
// fingerprint utilisateur lié (OnPeerBound après redémarrage/déverrouillage).
func TestPeerBoundReplaysPendingForBoundUser(t *testing.T) {
	contactStore := openEmissionStore(t, "contacts.db")
	conn := newFakeConn()
	fake := &fakeStore{pending: []store.Message{validPendingMessage(t)}}
	service := bareService(conn, fake, nil)
	service.contacts = contactStore
	service.mode = wiringFull
	fingerprint := "00112233445566778899aabbccddeeff"
	seedContact(t, contactStore, fingerprint, store.ContactStateAccepted)
	remote := mustUDPAddr(t, "127.0.0.1:9301")

	service.peerBound(remote, fingerprint)

	if len(conn.writes) == 0 {
		t.Fatal("peerBound did not replay pending messages for the bound user")
	}
}
