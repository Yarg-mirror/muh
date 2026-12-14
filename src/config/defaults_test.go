package config

import (
	"path/filepath"
	"testing"
	"time"
)

// testExeDir builds a found executable directory for tests.
func testExeDir(path string) executableDirectory {
	return executableDirectory{path: path, found: true}
}

func TestWithDefaultsClampsAndFills(t *testing.T) {
	cfg := withDefaults(Config{Port: 34568, PingInterval: time.Second}, testExeDir("/some/dir"))
	if cfg.PingInterval != pingMinimalInterval {
		t.Fatalf("ping = %v, want clamp to %v", cfg.PingInterval, pingMinimalInterval)
	}
	if want := filepath.Join("/some/dir", "uchat_34568.db"); cfg.DBPath != want {
		t.Fatalf("dbPath = %q, want %q", cfg.DBPath, want)
	}
	if len(cfg.Name) != nameLength {
		t.Fatalf("generated name %q len %d, want %d", cfg.Name, len(cfg.Name), nameLength)
	}
}

func TestWithDefaultsKeepsExplicitValues(t *testing.T) {
	in := Config{Port: 1, PingInterval: 30 * time.Second, DBPath: "custom.db", Name: "alice"}
	out := withDefaults(in, testExeDir("/some/dir"))
	if out != in {
		t.Fatalf("withDefaults(explicit) = %+v, want unchanged %+v", out, in)
	}
}

func TestDefaultDBPathWithoutExecutableDir(t *testing.T) {
	if got := defaultDBPath(1234, executableDirectory{path: "/ignored"}); got != "uchat_1234.db" {
		t.Fatalf("defaultDBPath no-exe = %q, want bare filename", got)
	}
}

func TestGenerateRandomNameShape(t *testing.T) {
	for range 50 {
		name := generateRandomName()
		if len(name) != nameLength {
			t.Fatalf("name %q len %d, want %d", name, len(name), nameLength)
		}
		for _, r := range name {
			isAlnum := (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
			if !isAlnum {
				t.Fatalf("name %q contains non-alphanumeric %q", name, r)
			}
		}
	}
}
