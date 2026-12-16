package main

import (
	"github.com/Yarg-mirror/muh/src/config"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadNodeIdentityCreatesPairNextToDB(t *testing.T) {
	base := filepath.Join(t.TempDir(), "uchat.db")
	first, err := loadNodeIdentity(base)
	if err != nil {
		t.Fatalf("loadNodeIdentity (create): %v", err)
	}
	for _, path := range []string{base + ".key", base + ".pub"} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected key file %s: %v", path, err)
		}
	}
	second, err := loadNodeIdentity(base)
	if err != nil {
		t.Fatalf("loadNodeIdentity (load): %v", err)
	}
	if first.ID() != second.ID() {
		t.Fatal("loadNodeIdentity regenerated an existing identity")
	}
}

func TestLoadNodeIdentityMemoryIsEphemeral(t *testing.T) {
	first, err := loadNodeIdentity(":memory:")
	if err != nil {
		t.Fatalf("loadNodeIdentity (:memory:): %v", err)
	}
	second, err := loadNodeIdentity(":memory:")
	if err != nil {
		t.Fatalf("loadNodeIdentity (:memory:, second): %v", err)
	}
	if first.ID() == second.ID() {
		t.Fatal(":memory: identities must be ephemeral and distinct")
	}
}

// Le transport web est éphémère (identité distincte à chaque appel), alors
// que le headless garde une clé de fichier durable.
func TestNodeTransportIdentityWebEphemeralHeadlessDurable(t *testing.T) {
	base := filepath.Join(t.TempDir(), "uchat.db")
	first, err := nodeTransportIdentity(config.Config{Mode: config.WebModeUI, DBPath: base})
	if err != nil {
		t.Fatalf("nodeTransportIdentity web (1): %v", err)
	}
	second, err := nodeTransportIdentity(config.Config{Mode: config.WebModeUI, DBPath: base})
	if err != nil {
		t.Fatalf("nodeTransportIdentity web (2): %v", err)
	}
	if first.ID() == second.ID() {
		t.Fatal("web transport identity must be ephemeral (distinct each startup)")
	}
	headless1, err := nodeTransportIdentity(config.Config{Mode: config.WebModeHeadless, DBPath: base})
	if err != nil {
		t.Fatalf("nodeTransportIdentity headless (1): %v", err)
	}
	headless2, err := nodeTransportIdentity(config.Config{Mode: config.WebModeHeadless, DBPath: base})
	if err != nil {
		t.Fatalf("nodeTransportIdentity headless (2): %v", err)
	}
	if headless1.ID() != headless2.ID() {
		t.Fatal("headless transport identity must be durable (file-backed)")
	}
}
