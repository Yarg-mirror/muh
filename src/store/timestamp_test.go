package store

import (
	"testing"
	"time"
)

func TestFormatTimestampFixedFractionOrdering(t *testing.T) {
	wholeSecond := formatTimestamp(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	halfSecond := formatTimestamp(time.Date(2026, 1, 1, 0, 0, 0, 500000000, time.UTC))
	if wholeSecond > halfSecond {
		t.Fatalf("whole-second %q must sort before half-second %q", wholeSecond, halfSecond)
	}
	if wholeSecond == halfSecond {
		t.Fatal("distinct instants must format distinctly")
	}
	for _, text := range []string{wholeSecond, halfSecond} {
		if len(text) != 30 {
			t.Fatalf("format length = %d (%q), want fixed 30", len(text), text)
		}
		if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
			t.Fatalf("parse %q: %v", text, err)
		}
	}
}
