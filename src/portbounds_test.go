package main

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
	invalid := []config{{port: 99999}, {webPort: -1}, {port: -1}}
	for _, cfg := range invalid {
		if err := validateConfig(cfg); err == nil {
			t.Fatalf("validateConfig(%+v) must fail", cfg)
		}
	}
	if err := validateConfig(config{port: 0, webPort: 0, name: "ok", logLevel: "info"}); err != nil {
		t.Fatalf("validateConfig(ephemeral ports) = %v, want nil", err)
	}
}
