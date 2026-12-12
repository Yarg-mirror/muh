package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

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
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })

	var buf bytes.Buffer
	SetDefault(NewLoggerWithStore(&buf, io.Discard, "debug"))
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
		logger := NewLoggerWithStore(&buf, io.Discard, names[tt.loggerLevel])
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

type fakeHandler struct {
	level slog.Level
	err   error
	got   int
	attrs int
	group string
}

func (f *fakeHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= f.level }
func (f *fakeHandler) Handle(context.Context, slog.Record) error {
	f.got++
	return f.err
}

func (f *fakeHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &fakeHandler{level: f.level, err: f.err, got: f.got, attrs: len(attrs)}
}

func (f *fakeHandler) WithGroup(name string) slog.Handler {
	return &fakeHandler{level: f.level, err: f.err, got: f.got, group: name}
}

func TestFanoutEnabledAnyAndFirstError(t *testing.T) {
	errBoom := errors.New("boom")
	off := &fakeHandler{level: slog.LevelError}
	on := &fakeHandler{level: slog.LevelInfo, err: errBoom}
	f := fanout{off, on}
	if !f.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("Enabled(info) = false, want any-of true")
	}
	if f.Enabled(context.Background(), slog.LevelDebug) {
		t.Fatal("Enabled(debug) = true, want false")
	}
	rec := slog.NewRecord(time.Now(), slog.LevelInfo, "x", 0)
	if err := f.Handle(context.Background(), rec); !errors.Is(err, errBoom) {
		t.Fatalf("Handle err = %v, want boom", err)
	}
	if off.got != 0 || on.got != 1 {
		t.Fatalf("got off=%d on=%d, want 0,1", off.got, on.got)
	}
	if _, ok := f.WithAttrs(nil).(fanout); !ok {
		t.Fatal("WithAttrs did not return fanout")
	}
	if _, ok := f.WithGroup("g").(fanout); !ok {
		t.Fatal("WithGroup did not return fanout")
	}
}

func TestParseLevelFallbackAndCase(t *testing.T) {
	if got := parseLevel("bogus"); got != slog.LevelInfo {
		t.Errorf("parseLevel(bogus) = %v, want Info", got)
	}
	if got := parseLevel("DEBUG"); got != slog.LevelDebug {
		t.Errorf("parseLevel(DEBUG) = %v, want Debug", got)
	}
}

func TestStoreConcurrentWriteRecent(t *testing.T) {
	s := NewStore(10)
	s.SetObserver(func(json.RawMessage) {})
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := range 50 {
				s.Write([]byte(fmt.Sprintf(`{"n":%d}`, w*100+i)))
				_ = s.Recent(3)
			}
		}(w)
	}
	wg.Wait()
	if got := len(s.Recent(0)); got != 10 {
		t.Fatalf("records = %d, want capped 10", got)
	}
	if got := len(NewStore(0).Recent(0)); got != 0 {
		t.Fatalf("NewStore(0) records = %d, want 0", got)
	}
}

func TestFailLogsAndWraps(t *testing.T) {
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	var buf bytes.Buffer
	SetDefault(NewLoggerWithStore(&buf, io.Discard, "debug"))
	sentinel := errors.New("boom")
	err := Fail("query messages", sentinel, "path", "x.db")
	if !errors.Is(err, sentinel) {
		t.Fatalf("Fail err = %v, want wrap of sentinel", err)
	}
	if err.Error() != "query messages: boom" {
		t.Fatalf("Fail err = %q, want %q", err, "query messages: boom")
	}
	out := buf.String()
	if !strings.Contains(out, "failed to query messages") || !strings.Contains(out, "path=x.db") {
		t.Fatalf("log out = %q, want failed-to line with path attr", out)
	}
}

func TestGraveExitsWithStatus1(t *testing.T) {
	if os.Getenv("GO_WANT_GRAVE") == "1" {
		SetDefault(NewLoggerWithStore(os.Stderr, io.Discard, "debug"))
		Grave("invariant broken", "detail", "test")
		t.Fatal("Grave returned")
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestGraveExitsWithStatus1")
	cmd.Env = append(os.Environ(), "GO_WANT_GRAVE=1")
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("exit err = %v, want exit 1; out=%s", err, out)
	}
	if !strings.Contains(string(out), "GRAVE") || !strings.Contains(string(out), "invariant broken") {
		t.Fatalf("out = %q, want GRAVE invariant broken", out)
	}
}

func TestParseLevelGraveAliases(t *testing.T) {
	for _, name := range []string{"grave", "fatal", "GRAVE"} {
		if got := parseLevel(name); got != LevelGrave {
			t.Errorf("parseLevel(%q) = %v, want LevelGrave", name, got)
		}
	}
}
