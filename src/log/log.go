// Package log centralises the application logger.
package log

import (
	"fmt"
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

// New returns a Logger backed by handler.
func New(handler slog.Handler) *Logger {
	return &Logger{slog.New(handler)}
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

// Fail logs err at error level as "failed to <wrap>" and returns err wrapped
// as "<wrap>: %w". Extra attrs are logged before the error. Use it where the
// log line and the returned wrap would otherwise duplicate each other;
// sentinel errors pass through %w untouched.
func Fail(wrap string, err error, args ...any) error {
	Error("failed to "+wrap, append(args, "error", err)...)
	return fmt.Errorf("%s: %w", wrap, err)
}

// SetDefault installs logger as the logger used by package-level helpers.
func SetDefault(logger *Logger) {
	slog.SetDefault(logger.Logger)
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
