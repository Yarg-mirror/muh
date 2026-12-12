package config

import (
	"strings"
	"testing"
)

func TestParseWebModeCombinations(t *testing.T) {
	cases := []struct {
		apiOnly  bool
		headless bool
		want     WebMode
		wantErr  bool
	}{
		{apiOnly: false, headless: false, want: WebModeUI},
		{apiOnly: true, headless: false, want: WebModeAPIOnly},
		{apiOnly: false, headless: true, want: WebModeHeadless},
		{apiOnly: true, headless: true, wantErr: true},
	}
	for _, tc := range cases {
		got, err := parseWebMode(tc.apiOnly, tc.headless)
		if tc.wantErr {
			if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
				t.Fatalf("parseWebMode(%v,%v) err = %v, want mutually exclusive", tc.apiOnly, tc.headless, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("parseWebMode(%v,%v) = %v,%v, want %v", tc.apiOnly, tc.headless, got, err, tc.want)
		}
	}
}

func TestApplyEnvDefaultsRejectsAPIOnlyAndHeadlessTogether(t *testing.T) {
	t.Setenv("UCHAT_API_ONLY", "true")
	t.Setenv("UCHAT_HEADLESS", "true")
	if _, _, err := applyEnvDefaults(codedDefaults()); err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("applyEnvDefaults err = %v, want mutually exclusive", err)
	}
}

func TestFileThenEnvModeConflictRejected(t *testing.T) {
	headless := true
	defaults, err := applyFileDefaults(codedDefaults(), &fileConfig{Headless: &headless})
	if err != nil {
		t.Fatalf("applyFileDefaults: %v", err)
	}
	t.Setenv("UCHAT_API_ONLY", "true")
	if _, _, err := applyEnvDefaults(defaults); err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("applyEnvDefaults after file headless err = %v, want mutually exclusive", err)
	}
}
