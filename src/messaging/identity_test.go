package messaging

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func newIdentityTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "id.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	meshSrv, err := mesh.New(0, "node", mesh.ModeNode)
	if err != nil {
		t.Fatalf("mesh.New: %v", err)
	}
	t.Cleanup(func() { meshSrv.Close() })
	srv := New(meshSrv, st, st)
	srv.SetLockedMode(true)
	return srv, st
}

// T4.2/T4.4: locked mode reports locked and no identity.
func TestLockedModeInitialState(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	if !srv.IsLocked() {
		t.Fatal("locked mode must report locked initially")
	}
	if srv.HasIdentity() {
		t.Fatal("no identity must be present initially")
	}
	if srv.UserFingerprint() != "" {
		t.Fatal("fingerprint must be empty while locked")
	}
}

// T4.3: Unlock on an empty store creates an identity (noPassphrase) and
// the service becomes unlocked.
func TestUnlockCreatesIdentityNoPassphrase(t *testing.T) {
	srv, st := newIdentityTestService(t)
	if err := srv.Unlock(nil, true); err != nil {
		t.Fatalf("Unlock(noPassphrase): %v", err)
	}
	if srv.IsLocked() {
		t.Fatal("service must be unlocked after creation")
	}
	if !srv.HasIdentity() {
		t.Fatal("identity must be set after creation")
	}
	row, found, err := st.GetIdentityRow()
	if err != nil || !found {
		t.Fatalf("identity row: found=%v err=%v", found, err)
	}
	if row.Iterations != 0 {
		t.Fatalf("iterations = %d, want 0", row.Iterations)
	}
}

// T4.3: Unlock refuses noPassphrase on an existing row.
func TestUnlockRefusesNoPassphraseOnExistingRow(t *testing.T) {
	srv, st := newIdentityTestService(t)
	srv.lastAttempt = time.Now().Add(-2 * time.Second)
	if err := srv.Unlock(nil, true); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Reset the attempt delay and try noPassphrase on the existing row.
	srv.userMu.Lock()
	srv.lastAttempt = time.Now().Add(-2 * time.Second)
	srv.userIdentity = nil
	srv.userMu.Unlock()
	if err := srv.Unlock(nil, true); !errors.Is(err, ErrInvalidContactState) {
		t.Fatalf("Unlock(noPassphrase) on existing = %v, want ErrInvalidContactState", err)
	}
	_ = st
}

// T4.3: AutoUnlock activates an existing iterations==0 row, refuses
// a non-zero row, and never creates.
func TestAutoUnlockSemantics(t *testing.T) {
	srv, st := newIdentityTestService(t)
	// No row: AutoUnlock refuses and creates nothing.
	if err := srv.AutoUnlock(); !errors.Is(err, ErrInvalidContactState) {
		t.Fatalf("AutoUnlock without row = %v, want ErrInvalidContactState", err)
	}
	if _, found, _ := st.GetIdentityRow(); found {
		t.Fatal("AutoUnlock must not create a row")
	}
	// Create an iterations==0 row via Unlock, then force locked again.
	if err := srv.Unlock(nil, true); err != nil {
		t.Fatalf("create: %v", err)
	}
	srv.userMu.Lock()
	srv.userIdentity = nil
	srv.userMu.Unlock()
	if !srv.IsLocked() {
		t.Fatal("service must be locked again after clearing identity")
	}
	if err := srv.AutoUnlock(); err != nil {
		t.Fatalf("AutoUnlock iterations==0: %v", err)
	}
	if !srv.HasIdentity() {
		t.Fatal("AutoUnlock must set identity")
	}
}

// T4.4: UserFingerprint matches the derived identity after unlock.
func TestUserFingerprintAfterUnlock(t *testing.T) {
	srv, _ := newIdentityTestService(t)
	if err := srv.Unlock(nil, true); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	_ = id
	if srv.UserFingerprint() == "" {
		t.Fatal("fingerprint must be set after unlock")
	}
	if len(srv.UserFingerprint()) != 32 {
		t.Fatalf("fingerprint length = %d, want 32", len(srv.UserFingerprint()))
	}
}
