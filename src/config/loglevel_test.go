package config

import "testing"

func TestValidateConfigRejectsUnknownLogLevel(t *testing.T) {
	for _, level := range []string{"bogus", "", "warning", "verbose"} {
		cfg := Config{Name: "ok", LogLevel: level}
		if err := validateConfig(cfg); err == nil {
			t.Fatalf("validateConfig(logLevel=%q) must fail", level)
		}
	}
	for _, level := range []string{"debug", "DEBUG", "info", "warn", "error", "grave", "fatal"} {
		cfg := Config{Name: "ok", LogLevel: level}
		if err := validateConfig(cfg); err != nil {
			t.Fatalf("validateConfig(logLevel=%q) = %v, want nil", level, err)
		}
	}
}
