package main

import "testing"

func TestValidateConfigRejectsUnknownLogLevel(t *testing.T) {
	for _, level := range []string{"bogus", "", "warning", "verbose"} {
		cfg := config{name: "ok", logLevel: level}
		if err := validateConfig(cfg); err == nil {
			t.Fatalf("validateConfig(logLevel=%q) must fail", level)
		}
	}
	for _, level := range []string{"debug", "DEBUG", "info", "warn", "error", "grave", "fatal"} {
		cfg := config{name: "ok", logLevel: level}
		if err := validateConfig(cfg); err != nil {
			t.Fatalf("validateConfig(logLevel=%q) = %v, want nil", level, err)
		}
	}
}
