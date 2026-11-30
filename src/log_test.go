package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestLevelName(t *testing.T) {
	cases := []struct {
		level slog.Level
		want  string
	}{
		{slog.LevelDebug, "DEBUG"},
		{slog.LevelInfo, "INFO"},
		{slog.LevelWarn, "WARN"},
		{slog.LevelError, "ERROR"},
	}
	for _, c := range cases {
		if got := levelName(c.level); got != c.want {
			t.Errorf("levelName(%d)=%q, want %q", c.level, got, c.want)
		}
	}
}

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
		logger := newLogger(&buf, lv.name)
		logger.Log(context.Background(), lv.level, "test", "marker", lv.name)
		out := buf.String()
		t.Logf("output:\n%s", out)
		want := strings.Contains(out, lv.name)
		if got := strings.Contains(out, "marker="+lv.name); got != want {
			t.Errorf("level %q: expected shown=%v, got %v", lv.name, want, got)
		}
	}
}

func TestLoggerLevelsThresholds(t *testing.T) {
	levels := []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError}
	names := map[slog.Level]string{
		slog.LevelDebug: "DEBUG",
		slog.LevelInfo:  "INFO",
		slog.LevelWarn:  "WARN",
		slog.LevelError: "ERROR",
	}

	thresholds := []struct {
		name  string
		level string
		want  map[slog.Level]bool
	}{
		{
			name:  "debug",
			level: "debug",
			want: map[slog.Level]bool{
				slog.LevelDebug: true,
				slog.LevelInfo:  true,
				slog.LevelWarn:  true,
				slog.LevelError: true,
			},
		},
		{
			name:  "info",
			level: "info",
			want: map[slog.Level]bool{
				slog.LevelDebug: false,
				slog.LevelInfo:  true,
				slog.LevelWarn:  true,
				slog.LevelError: true,
			},
		},
		{
			name:  "warn",
			level: "warn",
			want: map[slog.Level]bool{
				slog.LevelDebug: false,
				slog.LevelInfo:  false,
				slog.LevelWarn:  true,
				slog.LevelError: true,
			},
		},
		{
			name:  "error",
			level: "error",
			want: map[slog.Level]bool{
				slog.LevelDebug: false,
				slog.LevelInfo:  false,
				slog.LevelWarn:  false,
				slog.LevelError: true,
			},
		},
	}

	for _, tt := range thresholds {
		t.Run("threshold "+tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := newLogger(&buf, tt.level)
			for _, lv := range levels {
				logger.Log(context.Background(), lv, "test", "marker", names[lv])
			}
			out := buf.String()
			t.Logf("threshold %s output:\n%s", tt.name, out)
			for _, lv := range levels {
				want := tt.want[lv]
				got := strings.Contains(out, "marker="+names[lv])
				if got != want {
					t.Errorf("threshold %q: marker %q expected shown=%v, got %v",
						tt.name, names[lv], want, got)
				}
			}
		})
	}
}
