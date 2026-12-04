// Package log centralises the application logger.
package log

import (
	"io"
	"log/slog"
	"strings"
)

// Logger is the application logger. Its embedded slog.Logger provides the
// usual Debug/Info/Warn/Error methods.
type Logger struct {
	*slog.Logger
}

// NewLogger returns a text logger writing to w, filtering below level.
// Unknown level names fall back to info.
func NewLogger(w io.Writer, level string) *Logger {
	var lvl slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return &Logger{slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: lvl}))}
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
