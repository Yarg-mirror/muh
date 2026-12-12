package config

import "testing"

func TestApplyEnvDefaultsRejectsOutOfRangePorts(t *testing.T) {
	unsetConfigEnv(t)
	cases := []struct {
		name  string
		value string
	}{
		{name: "UCHAT_PORT", value: "99999"},
		{name: "UCHAT_WEB_PORT", value: "-1"},
	}
	for _, tc := range cases {
		t.Setenv(tc.name, tc.value)
		if _, _, err := applyEnvDefaults(codedDefaults()); err == nil {
			t.Fatalf("%s=%s must fail", tc.name, tc.value)
		}
	}
}

func TestApplyFileDefaultsRejectsOutOfRangePorts(t *testing.T) {
	bigPort := 99999
	negativePort := -1
	cases := []*fileConfig{
		{Port: &bigPort},
		{WebPort: &bigPort},
		{Port: &negativePort},
	}
	for _, fileCfg := range cases {
		if _, err := applyFileDefaults(codedDefaults(), fileCfg); err == nil {
			t.Fatalf("file %+v must fail", fileCfg)
		}
	}
}

func TestValidateConfigRejectsOutOfRangePorts(t *testing.T) {
	invalid := []Config{{Port: 99999}, {WebPort: -1}, {Port: -1}}
	for _, cfg := range invalid {
		if err := validateConfig(cfg); err == nil {
			t.Fatalf("validateConfig(%+v) must fail", cfg)
		}
	}
	if err := validateConfig(Config{Port: 0, WebPort: 0, Name: "ok", LogLevel: "info"}); err != nil {
		t.Fatalf("validateConfig(ephemeral ports) = %v, want nil", err)
	}
}
func TestValidateConfigUPnPPortBounds(t *testing.T) {
	for _, port := range []int{-1, 65536} {
		cfg := Config{Name: "alice", UPnPExternalPort: port}
		if err := validateConfig(cfg); err == nil {
			t.Fatalf("port %d: validateConfig = nil, want error", port)
		}
	}
	if err := validateConfig(Config{Name: "alice", UPnPExternalPort: 65535, LogLevel: "info"}); err != nil {
		t.Fatalf("port 65535: validateConfig = %v, want nil", err)
	}
}
