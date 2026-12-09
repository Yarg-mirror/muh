// Package log centralises the application logger.
package log

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

// HistorySize is the number of recent records kept for the logs endpoint.
const HistorySize = 80

// LevelGrave is above Error: for unrecoverable states where continuing
// would corrupt behaviour (offensive programming). See Grave.
const LevelGrave = slog.LevelError + 4

// Logger is the application logger. Its embedded slog.Logger provides the
// usual Debug/Info/Warn/Error methods.
type Logger struct {
	*slog.Logger
}

// handlerOptions returns options rendering LevelGrave as "GRAVE"
// (slog would otherwise print "ERROR+4").
func handlerOptions(level string) *slog.HandlerOptions {
	return &slog.HandlerOptions{
		Level: parseLevel(level),
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey {
				if lvl, ok := a.Value.Any().(slog.Level); ok && lvl == LevelGrave {
					return slog.String(slog.LevelKey, "GRAVE")
				}
			}
			return a
		},
	}
}

// NewLogger returns a text logger writing to w, filtering below level.
// Unknown level names fall back to info.
func NewLogger(w io.Writer, level string) *Logger {
	return New(slog.NewTextHandler(w, handlerOptions(level)))
}

// NewLoggerWithStore returns a logger writing text records to w and the same
// records as JSON to store.
func NewLoggerWithStore(w io.Writer, store io.Writer, level string) *Logger {
	opts := handlerOptions(level)
	return New(fanout{
		slog.NewTextHandler(w, opts),
		slog.NewJSONHandler(store, opts),
	})
}

// New returns a Logger backed by handler.
func New(handler slog.Handler) *Logger {
	if handler == nil {
		Grave("nil log handler")
	}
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
	case "grave", "fatal":
		return LevelGrave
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
	if logger == nil || logger.Logger == nil {
		Grave("nil default logger")
	}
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

// Grave logs at LevelGrave and exits with status 1. It never returns.
// Reserve it for invariant breaks and unrecoverable states; ordinary
// failures belong at Error with a returned error.
func Grave(msg string, args ...any) {
	slog.Log(context.Background(), LevelGrave, msg, args...)
	os.Exit(1)
}

// Grave logs at LevelGrave and exits with status 1. It never returns.
func (l *Logger) Grave(msg string, args ...any) {
	l.Log(context.Background(), LevelGrave, msg, args...)
	os.Exit(1)
}
