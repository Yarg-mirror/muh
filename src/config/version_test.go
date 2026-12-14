package config

import (
	"errors"
	"strings"
	"testing"
)

func TestBuildVersionTextMentionsModule(t *testing.T) {
	text := buildVersionText()
	if !strings.Contains(text, "github.com/Yarg-mirror/muh") {
		t.Fatalf("version text = %q, want module path", text)
	}
	if !strings.HasSuffix(text, "\n") {
		t.Fatalf("version text = %q, want trailing newline", text)
	}
}

func TestParseFlagsFromVersionRequestsExit(t *testing.T) {
	_, err := parseFlagsFrom([]string{"-version"}, testExeDir(t.TempDir()))
	if !errors.Is(err, errVersionRequested) {
		t.Fatalf("parse -version error = %v, want errVersionRequested", err)
	}
}
