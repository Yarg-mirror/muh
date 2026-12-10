package envelope

import (
	"testing"
	"time"
)

func TestGoodbyePayloadRoundTrip(t *testing.T) {
	ts := time.Date(2026, 12, 10, 12, 0, 0, 123456789, time.UTC)
	payload := EncodeGoodbye(ts)
	if len(payload) != 8 {
		t.Fatalf("EncodeGoodbye len = %d, want 8", len(payload))
	}
	got, err := DecodeGoodbye(payload)
	if err != nil {
		t.Fatalf("DecodeGoodbye: %v", err)
	}
	if !got.Equal(ts) {
		t.Errorf("DecodeGoodbye = %v, want %v", got, ts)
	}
}

func TestDecodeGoodbyeRejectsWrongLength(t *testing.T) {
	for _, n := range []int{0, 7, 9} {
		if _, err := DecodeGoodbye(make([]byte, n)); err == nil {
			t.Errorf("DecodeGoodbye(%d bytes) succeeded, want error", n)
		}
	}
}
