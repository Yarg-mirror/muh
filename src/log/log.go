// Package log centralises the application logger.
package log

import (
	"context"
	"io"
	"log/slog"
	"strings"
)

// HistorySize is the number of recent records kept for the logs endpoint.
const HistorySize = 80

// Logger is the application logger. Its embedded slog.Logger provides the
// usual Debug/Info/Warn/Error methods.
type Logger struct {
	*slog.Logger
}

// NewLogger returns a text logger writing to w, filtering below level.
// Unknown level names fall back to info.
func NewLogger(w io.Writer, level string) *Logger {
	return New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: parseLevel(level)}))
}

// NewLoggerWithStore returns a logger writing text records to w and the same
// records as JSON to store.
func NewLoggerWithStore(w io.Writer, store io.Writer, level string) *Logger {
	opts := &slog.HandlerOptions{Level: parseLevel(level)}
	return New(fanout{
		slog.NewTextHandler(w, opts),
		slog.NewJSONHandler(store, opts),
	})
}

// New returns a Logger backed by h.
func New(h slog.Handler) *Logger {
	return &Logger{slog.New(h)}
}

func parseLevel(level string) slog.Level {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// fanout sends each record to every handler.
type fanout []slog.Handler

func (f fanout) Enabled(ctx context.Context, level slog.Level) bool {
	for _, h := range f {
		if h.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
	var firstErr error
	for _, h := range f {
		if !h.Enabled(ctx, r.Level) {
			continue
		}
		if err := h.Handle(ctx, r); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (f fanout) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithAttrs(attrs)
	}
	return out
}

func (f fanout) WithGroup(name string) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithGroup(name)
	}
	return out
}

// SetDefault installs l as the logger used by package-level helpers.
func SetDefault(l *Logger) {
	slog.SetDefault(l.Logger)
}

// Default returns the logger used by package-level helpers.
func Default() *Logger {
	return &Logger{slog.Default()}
}

// Debug logs a debug record on the default logger.
func Debug(msg string, args ...any) {
	slog.Debug(msg, args...)
}

// Info logs an info record on the default logger.
func Info(msg string, args ...any) {
	slog.Info(msg, args...)
}

// Warn logs a warning record on the default logger.
func Warn(msg string, args ...any) {
	slog.Warn(msg, args...)
}

// Error logs an error record on the default logger.
func Error(msg string, args ...any) {
	slog.Error(msg, args...)
}
