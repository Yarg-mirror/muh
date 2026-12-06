package log

import (
	"context"
	"log/slog"
)

// fanout sends each record to every handler.
type fanout []slog.Handler

func (handlers fanout) Enabled(ctx context.Context, level slog.Level) bool {
	for _, handler := range handlers {
		if handler.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (handlers fanout) Handle(ctx context.Context, record slog.Record) error {
	var firstErr error
	for _, handler := range handlers {
		if !handler.Enabled(ctx, record.Level) {
			continue
		}
		if err := handler.Handle(ctx, record); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (handlers fanout) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := make(fanout, len(handlers))
	for i, handler := range handlers {
		out[i] = handler.WithAttrs(attrs)
	}
	return out
}

func (handlers fanout) WithGroup(name string) slog.Handler {
	out := make(fanout, len(handlers))
	for i, handler := range handlers {
		out[i] = handler.WithGroup(name)
	}
	return out
}
