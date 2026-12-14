package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeConfigFile(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config file: %v", err)
	}
	return path
}

func TestScanConfigFlag(t *testing.T) {
	cases := []struct {
		name      string
		args      []string
		wantPath  string
		wantFound bool
	}{
		{"none", []string{"-port", "1"}, "", false},
		{"separate", []string{"-config", "x.json"}, "x.json", true},
		{"equals", []string{"-config=x.json"}, "x.json", true},
		{"double dash", []string{"--config", "x.json"}, "x.json", true},
		{"last wins", []string{"-config", "a.json", "-config", "b.json"}, "b.json", true},
		{"after terminator", []string{"--", "-config", "x.json"}, "", false},
		{"missing value", []string{"-config"}, "", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			gotPath, gotFound := scanConfigFlag(testCase.args)
			if gotPath != testCase.wantPath || gotFound != testCase.wantFound {
				t.Errorf("scanConfigFlag(%v) = %q, %v; want %q, %v",
					testCase.args, gotPath, gotFound,
					testCase.wantPath, testCase.wantFound)
			}
		})
	}
}

func TestApplyFileDefaultsOverridesCodedDefaults(t *testing.T) {
	dir := t.TempDir()
	path := writeConfigFile(t, dir,
		"{\"port\": 40000, \"name\": \"bob\", \"ping-interval\": \"30s\", \"headless\": true}\n")
	fileCfg, err := loadFileConfig(path)
	if err != nil {
		t.Fatalf("loadFileConfig: %v", err)
	}
	got, err := applyFileDefaults(codedDefaults(), fileCfg)
	if err != nil {
		t.Fatalf("applyFileDefaults: %v", err)
	}
	if got.Port != 40000 || got.Name != "bob" || got.Mode != WebModeHeadless {
		t.Fatalf("applied = %+v, want port/name/headless from file", got)
	}
	if got.PingInterval != 30*time.Second {
		t.Fatalf("pingInterval = %v, want 30s", got.PingInterval)
	}
	if got.WebPort != defaultWebPort || !got.UPnPEnabled {
		t.Fatalf("absent fields changed: %+v", got)
	}
}

func TestLoadFileConfigIgnoresUnknownField(t *testing.T) {
	dir := t.TempDir()
	path := writeConfigFile(t, dir, "{\"bogus\": 1, \"port\": 40003}\n")
	loaded, err := loadFileConfig(path)
	if err != nil {
		t.Fatalf("unknown field must be ignored, not fatal: %v", err)
	}
	if loaded.Port == nil || *loaded.Port != 40003 {
		t.Fatalf("loaded port = %v, want 40003", loaded.Port)
	}
}

func TestApplyFileDefaultsRejectsInvalidPingInterval(t *testing.T) {
	dir := t.TempDir()
	path := writeConfigFile(t, dir, "{\"ping-interval\": \"soon\"}\n")
	fileCfg, err := loadFileConfig(path)
	if err != nil {
		t.Fatalf("loadFileConfig: %v", err)
	}
	if _, err := applyFileDefaults(codedDefaults(), fileCfg); err == nil {
		t.Fatal("invalid ping-interval must be rejected")
	}
}

func TestSeedConfigFileIfAbsent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := Config{Port: 40001, Name: "seeded", PingInterval: 25 * time.Second}
	written, err := seedConfigFileIfAbsent(path, cfg, testExeDir("/some/dir"))
	if err != nil {
		t.Fatalf("seedConfigFileIfAbsent: %v", err)
	}
	if !written {
		t.Fatal("first seed must write the file")
	}
	loaded, err := loadFileConfig(path)
	if err != nil {
		t.Fatalf("load seeded file: %v", err)
	}
	if loaded.Port == nil || *loaded.Port != 40001 {
		t.Fatalf("seeded port = %v, want 40001", loaded.Port)
	}
	if loaded.Name == nil || *loaded.Name != "seeded" {
		t.Fatalf("seeded name = %v, want seeded", loaded.Name)
	}
	written, err = seedConfigFileIfAbsent(path, cfg, testExeDir("/some/dir"))
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if written {
		t.Fatal("second seed must not overwrite an existing file")
	}
}

func TestParseFlagsFromSeedsAbsentConfigFile(t *testing.T) {
	dir := t.TempDir()
	cfg, err := parseFlagsFrom([]string{"-port", "40001", "-name", "seeded"}, testExeDir(dir))
	if err != nil {
		t.Fatalf("parseFlagsFrom: %v", err)
	}
	if cfg.Port != 40001 || cfg.Name != "seeded" {
		t.Fatalf("cfg = %+v, want seeded flag values", cfg)
	}
	path := filepath.Join(dir, "config.json")
	loaded, err := loadFileConfig(path)
	if err != nil {
		t.Fatalf("seeded file missing or invalid: %v", err)
	}
	if loaded.Port == nil || *loaded.Port != 40001 {
		t.Fatalf("seeded port = %v, want 40001", loaded.Port)
	}
	if loaded.DBPath != nil {
		t.Fatalf("seeded db = %q, want absent (recomputed default)", *loaded.DBPath)
	}
	again, err := parseFlagsFrom(nil, testExeDir(dir))
	if err != nil {
		t.Fatalf("second parse without flags: %v", err)
	}
	if again.Port != 40001 || again.Name != "seeded" {
		t.Fatalf("second cfg = %+v, want values from seeded file", again)
	}
}

func TestParseFlagsFromFilePriority(t *testing.T) {
	dir := t.TempDir()
	writeConfigFile(t, dir, "{\"port\": 40002, \"name\": \"fromfile\"}\n")
	cfg, err := parseFlagsFrom([]string{"-name", "fromflag"}, testExeDir(dir))
	if err != nil {
		t.Fatalf("parseFlagsFrom: %v", err)
	}
	if cfg.Name != "fromflag" {
		t.Fatalf("name = %q, want explicit flag to win", cfg.Name)
	}
	if cfg.Port != 40002 {
		t.Fatalf("port = %d, want file value over coded default", cfg.Port)
	}
}

func TestParseFlagsFromExplicitMissingConfigSeedsWithFlags(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.json")
	args := []string{"-config", missing, "-port", "40004", "-name", "explicitseed"}
	cfg, err := parseFlagsFrom(args, testExeDir(dir))
	if err != nil {
		t.Fatalf("missing explicit config must seed, not fail: %v", err)
	}
	if cfg.Port != 40004 || cfg.Name != "explicitseed" {
		t.Fatalf("cfg = %+v, want default config overridden by flags", cfg)
	}
	loaded, err := loadFileConfig(missing)
	if err != nil {
		t.Fatalf("seeded explicit config missing or invalid: %v", err)
	}
	if loaded.Port == nil || *loaded.Port != 40004 {
		t.Fatalf("seeded port = %v, want 40004", loaded.Port)
	}
	if loaded.Name == nil || *loaded.Name != "explicitseed" {
		t.Fatalf("seeded name = %v, want explicitseed", loaded.Name)
	}
}

func TestParseFlagsFromInvalidFileFails(t *testing.T) {
	dir := t.TempDir()
	writeConfigFile(t, dir, "{\"port\": \"not-a-number\"}\n")
	if _, err := parseFlagsFrom(nil, testExeDir(dir)); err == nil {
		t.Fatal("invalid config file must fail")
	}
}

func TestParseFlagsFromUnstartableConfigFails(t *testing.T) {
	dir := t.TempDir()
	args := []string{"-headless", "-api-only"}
	if _, err := parseFlagsFrom(args, testExeDir(dir)); err == nil {
		t.Fatal("merged config that cannot start must fail")
	}
	path := filepath.Join(dir, "config.json")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("no seed file must be written on failure, stat err = %v", err)
	}
}

func TestParseFlagsFromEnvOverridesFileButFlagWins(t *testing.T) {
	unsetConfigEnv(t)
	dir := t.TempDir()
	path := writeConfigFile(t, dir, "{\"port\": 40002, \"name\": \"fromfile\"}\n")
	t.Setenv("UCHAT_PORT", "40005")
	t.Setenv("UCHAT_NAME", "envname")
	cfg, err := parseFlagsFrom([]string{"-name", "flagname"}, testExeDir(dir))
	if err != nil {
		t.Fatalf("parseFlagsFrom: %v", err)
	}
	if cfg.Port != 40005 {
		t.Fatalf("port = %d, want env over file", cfg.Port)
	}
	if cfg.Name != "flagname" {
		t.Fatalf("name = %q, want explicit flag over env", cfg.Name)
	}
	loaded, err := loadFileConfig(path)
	if err != nil {
		t.Fatalf("load existing file: %v", err)
	}
	if loaded.Port == nil || *loaded.Port != 40002 {
		t.Fatalf("existing file port = %v, want unchanged 40002", loaded.Port)
	}
}

func TestParseFlagsFromEnvDeclaredDisablesSeed(t *testing.T) {
	unsetConfigEnv(t)
	dir := t.TempDir()
	t.Setenv("UCHAT_PORT", "40006")
	cfg, err := parseFlagsFrom(nil, testExeDir(dir))
	if err != nil {
		t.Fatalf("parseFlagsFrom: %v", err)
	}
	if cfg.Port != 40006 {
		t.Fatalf("port = %d, want env value", cfg.Port)
	}
	path := filepath.Join(dir, "config.json")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("env-declared start must not seed, stat err = %v", err)
	}
}

func TestParseFlagsFromExplicitMissingWithEnvDoesNotSeed(t *testing.T) {
	unsetConfigEnv(t)
	dir := t.TempDir()
	t.Setenv("UCHAT_PORT", "40007")
	missing := filepath.Join(dir, "absent.json")
	cfg, err := parseFlagsFrom([]string{"-config", missing}, testExeDir(dir))
	if err != nil {
		t.Fatalf("parseFlagsFrom: %v", err)
	}
	if cfg.Port != 40007 {
		t.Fatalf("port = %d, want env value", cfg.Port)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("env-declared start must not seed, stat err = %v", err)
	}
}

func TestParseFlagsFromEnvConfigPathSeedsWhenAbsent(t *testing.T) {
	unsetConfigEnv(t)
	dir := t.TempDir()
	missing := filepath.Join(dir, "from-env.json")
	t.Setenv("UCHAT_CONFIG", missing)
	cfg, err := parseFlagsFrom(nil, testExeDir(dir))
	if err != nil {
		t.Fatalf("parseFlagsFrom: %v", err)
	}
	if cfg.Port != defaultPort {
		t.Fatalf("port = %d, want coded default", cfg.Port)
	}
	if _, err := loadFileConfig(missing); err != nil {
		t.Fatalf("env config path must be seeded: %v", err)
	}
}

func TestParseFlagsFromArgConfigPathWinsOverEnvPath(t *testing.T) {
	unsetConfigEnv(t)
	dir := t.TempDir()
	envPath := filepath.Join(dir, "from-env.json")
	argPath := filepath.Join(dir, "from-arg.json")
	t.Setenv("UCHAT_CONFIG", envPath)
	if _, err := parseFlagsFrom([]string{"-config", argPath}, testExeDir(dir)); err != nil {
		t.Fatalf("parseFlagsFrom: %v", err)
	}
	if _, err := loadFileConfig(argPath); err != nil {
		t.Fatalf("arg config path must be seeded: %v", err)
	}
	if _, err := os.Stat(envPath); !os.IsNotExist(err) {
		t.Fatalf("env config path must lose to arg, stat err = %v", err)
	}
}
