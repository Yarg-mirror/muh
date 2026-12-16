package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

var configEnvNames = []string{
	"UCHAT_PORT", "UCHAT_BOOTSTRAP", "UCHAT_PING_INTERVAL",
	"UCHAT_WEB_PORT", "UCHAT_WEB_ADDR", "UCHAT_DB", "UCHAT_IDENTITY_FILE", "UCHAT_LOG_LEVEL",
	"UCHAT_API_ONLY", "UCHAT_HEADLESS", "UCHAT_NAME",
	"UCHAT_UPNP",
	"UCHAT_UPNP_EXTERNAL_PORT", "UCHAT_CONFIG",
}

func unsetConfigEnv(t *testing.T) {
	t.Helper()
	for _, name := range configEnvNames {
		if value, present := os.LookupEnv(name); present {
			t.Setenv(name, value)
		} else {
			os.Unsetenv(name)
		}
	}
}

func TestApplyEnvDefaultsOverridesProvidedDefaults(t *testing.T) {
	unsetConfigEnv(t)
	t.Setenv("UCHAT_PORT", "40005")
	t.Setenv("UCHAT_PING_INTERVAL", "30s")
	t.Setenv("UCHAT_HEADLESS", "true")
	t.Setenv("UCHAT_NAME", "")
	defaults := codedDefaults()
	defaults.Name = "fromfile"
	got, declared, err := applyEnvDefaults(defaults)
	if err != nil {
		t.Fatalf("applyEnvDefaults: %v", err)
	}
	if !declared {
		t.Fatal("declared env variables must be reported")
	}
	if got.Port != 40005 || got.PingInterval != 30*time.Second || got.Mode != WebModeHeadless {
		t.Fatalf("applied = %+v, want env port/ping/headless", got)
	}
	if got.Name != "" {
		t.Fatalf("empty UCHAT_NAME = %q, want declared empty override", got.Name)
	}
}

func TestApplyEnvDefaultsReportsNoneDeclared(t *testing.T) {
	unsetConfigEnv(t)
	got, declared, err := applyEnvDefaults(codedDefaults())
	if err != nil {
		t.Fatalf("applyEnvDefaults: %v", err)
	}
	if declared {
		t.Fatal("no UCHAT variable set, declared must be false")
	}
	if got.Port != defaultPort {
		t.Fatalf("port = %d, want coded default %d", got.Port, defaultPort)
	}
}

func TestApplyEnvDefaultsRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name     string
		variable string
		value    string
	}{
		{"port", "UCHAT_PORT", "soon"},
		{"empty port", "UCHAT_PORT", ""},
		{"ping interval", "UCHAT_PING_INTERVAL", "soon"},
		{"headless", "UCHAT_HEADLESS", "maybe"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			unsetConfigEnv(t)
			t.Setenv(testCase.variable, testCase.value)
			_, _, err := applyEnvDefaults(codedDefaults())
			if err == nil {
				t.Fatalf("%s=%q must be rejected", testCase.variable, testCase.value)
			}
			if !strings.Contains(err.Error(), testCase.variable) {
				t.Fatalf("error %q must name %s", err, testCase.variable)
			}
		})
	}
}
