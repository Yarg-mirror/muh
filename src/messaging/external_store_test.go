package messaging

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func newFileIdentityService(t *testing.T, st *store.Store, filePath string) (*Service, *mesh.Server) {
	t.Helper()
	meshSrv, err := mesh.New(0, "file-node", mesh.ModeNode)
	if err != nil {
		t.Fatalf("mesh.New: %v", err)
	}
	t.Cleanup(func() { meshSrv.Close() })
	service := New(meshSrv, st, st)
	service.SetIdentityFile(filePath)
	service.SetLockedMode(true)
	return service, meshSrv
}

func TestExternalIdentityFileCreateAndReload(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "id.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	filePath := filepath.Join(t.TempDir(), "identity.bin")

	service, _ := newFileIdentityService(t, st, filePath)
	if err := service.Unlock([]byte("secret"), false); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	wp, err := os.Stat(filePath)
	if err != nil {
		t.Fatalf("external file missing: %v", err)
	}
	if wp.Mode().Perm() != 0o600 {
		t.Fatalf("file permissions = %o, want 600", wp.Mode().Perm())
	}
	// No double write: the database identity table stays empty.
	if _, found, err := st.GetIdentityRow(); err != nil || found {
		t.Fatalf("db row written with file container: found=%v err=%v", found, err)
	}
	fp := service.UserFingerprint()
	service2, _ := newFileIdentityService(t, st, filePath)
	if err := service2.Unlock([]byte("secret"), false); err != nil {
		t.Fatalf("Unlock reload: %v", err)
	}
	if service2.UserFingerprint() != fp {
		t.Fatalf("reloaded fingerprint = %q, want %q", service2.UserFingerprint(), fp)
	}
}

func TestExternalIdentityAutoUnlockNoPassphrase(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "id.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	filePath := filepath.Join(t.TempDir(), "identity.bin")
	service, _ := newFileIdentityService(t, st, filePath)
	if err := service.Unlock(nil, true); err != nil {
		t.Fatalf("Unlock noPassphrase: %v", err)
	}
	fp := service.UserFingerprint()
	service2, _ := newFileIdentityService(t, st, filePath)
	if err := service2.AutoUnlock(); err != nil {
		t.Fatalf("AutoUnlock: %v", err)
	}
	if service2.UserFingerprint() != fp {
		t.Fatalf("auto-unlocked fingerprint mismatch")
	}
}

func TestDatabaseRowWinsOverExternalFile(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "id.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	filePath := filepath.Join(t.TempDir(), "identity.bin")

	// Create an identity in the database (db container).
	_, dbService := newServiceNode(t, "db-node", st)
	dbService.SetLockedMode(true)
	if err := dbService.Unlock([]byte("dbpass"), false); err != nil {
		t.Fatalf("db Unlock: %v", err)
	}
	dbFP := dbService.UserFingerprint()

	// Write a different identity in the external file.
	other, err := identity.Generate()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	enc, err := identity.EncryptSeed(other.SeedBytes(), []byte("filepass"), identity.PasswordIterations)
	if err != nil {
		t.Fatalf("EncryptSeed: %v", err)
	}
	if err := identity.SaveEncryptedSeedFile(filePath, enc); err != nil {
		t.Fatalf("SaveEncryptedSeedFile: %v", err)
	}

	// With both present the database row wins (strict precedence).
	service, _ := newFileIdentityService(t, st, filePath)
	service.lastAttempt = time.Now().Add(-2 * time.Second)
	if err := service.Unlock([]byte("filepass"), false); err == nil {
		t.Fatal("file identity used while a database row exists")
	}
	service.userMu.Lock()
	service.lastAttempt = time.Now().Add(-2 * time.Second)
	service.userMu.Unlock()
	if err := service.Unlock([]byte("dbpass"), false); err != nil {
		t.Fatalf("Unlock db identity: %v", err)
	}
	if service.UserFingerprint() != dbFP {
		t.Fatalf("fingerprint = %q, want db %q", service.UserFingerprint(), dbFP)
	}
}
