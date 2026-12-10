package main

import (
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
