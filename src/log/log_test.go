package log

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestLoggerLevels(t *testing.T) {
	levels := []struct {
		level slog.Level
		name  string
	}{
		{slog.LevelDebug, "DEBUG"},
		{slog.LevelInfo, "INFO"},
		{slog.LevelWarn, "WARN"},
		{slog.LevelError, "ERROR"},
	}
	for _, lv := range levels {
		t.Logf("--- level %s ---", lv.name)
		var buf bytes.Buffer
		logger := NewLogger(&buf, lv.name)
		logger.Log(context.Background(), lv.level, "test", "marker", lv.name)
		out := buf.String()
		t.Logf("output:\n%s", out)
		want := strings.Contains(out, lv.name)
		if got := strings.Contains(out, "marker="+lv.name); got != want {
			t.Errorf("level %q: expected shown=%v, got %v", lv.name, want, got)
		}
	}
}

func TestLoggerWithStore(t *testing.T) {
	var text bytes.Buffer
	logStore := NewStore(HistorySize)
	logger := NewLoggerWithStore(&text, logStore, "info")

	logger.Debug("hidden")
	logger.Info("hello", "peer", "alice")

	if strings.Contains(text.String(), "hidden") {
		t.Fatalf("debug record leaked to text output: %q", text.String())
	}
	if !strings.Contains(text.String(), "peer=alice") {
		t.Fatalf("text output missing record: %q", text.String())
	}

	records := logStore.Recent(0)
	if len(records) != 1 {
		t.Fatalf("got %d stored records, want 1", len(records))
	}
	if !strings.Contains(string(records[0]), `"msg":"hello"`) ||
		!strings.Contains(string(records[0]), `"peer":"alice"`) {
		t.Fatalf("unexpected JSON record: %s", records[0])
	}
}

func TestDefaultLoggerHelpers(t *testing.T) {
	prev := Default()
	t.Cleanup(func() { SetDefault(prev) })

	var buf bytes.Buffer
	SetDefault(NewLogger(&buf, "debug"))
	Info("hello", "marker", "default")
	if !strings.Contains(buf.String(), "hello") ||
		!strings.Contains(buf.String(), "marker=default") {
		t.Fatalf("default logger output missing record: %q", buf.String())
	}
}

func TestLoggerLevelsThresholds(t *testing.T) {
	names := map[slog.Level]string{
		slog.LevelDebug: "DEBUG",
		slog.LevelInfo:  "INFO",
		slog.LevelWarn:  "WARN",
		slog.LevelError: "ERROR",
	}

	thresholds := []struct {
		loggerLevel slog.Level
		msgLevel    slog.Level
		wantLog     bool
	}{
		{slog.LevelDebug, slog.LevelDebug, true},
		{slog.LevelDebug, slog.LevelInfo, true},
		{slog.LevelDebug, slog.LevelWarn, true},
		{slog.LevelDebug, slog.LevelError, true},
		{slog.LevelInfo, slog.LevelDebug, false},
		{slog.LevelInfo, slog.LevelInfo, true},
		{slog.LevelInfo, slog.LevelWarn, true},
		{slog.LevelInfo, slog.LevelError, true},
		{slog.LevelWarn, slog.LevelDebug, false},
		{slog.LevelWarn, slog.LevelInfo, false},
		{slog.LevelWarn, slog.LevelWarn, true},
		{slog.LevelWarn, slog.LevelError, true},
		{slog.LevelError, slog.LevelDebug, false},
		{slog.LevelError, slog.LevelInfo, false},
		{slog.LevelError, slog.LevelWarn, false},
		{slog.LevelError, slog.LevelError, true},
	}

	for _, tt := range thresholds {
		var buf bytes.Buffer
		logger := NewLogger(&buf, names[tt.loggerLevel])
		logger.Log(context.Background(), tt.msgLevel, "test")
		if tt.wantLog {
			if buf.Len() == 0 {
				t.Errorf("threshold %s: expected output, got empty", names[tt.msgLevel])
			}
		} else {
			if buf.Len() != 0 {
				t.Errorf("threshold %s: expected no output, got %q", names[tt.msgLevel], buf.String())
			}
		}
	}
}
