package log

import (
	"encoding/json"
	"testing"
)

func TestStoreKeepsRecent(t *testing.T) {
	st := NewStore(2)
	for _, line := range []string{`{"msg":"one"}`, `{"msg":"two"}`, `{"msg":"three"}`} {
		if _, err := st.Write([]byte(line)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	got := st.Recent(0)
	if len(got) != 2 {
		t.Fatalf("got %d records, want 2", len(got))
	}
	if string(got[0]) != `{"msg":"two"}` || string(got[1]) != `{"msg":"three"}` {
		t.Fatalf("unexpected records: %q", got)
	}
}

func TestStoreRecentLimitAndInvalid(t *testing.T) {
	st := NewStore(3)
	if _, err := st.Write([]byte("not json")); err != nil {
		t.Fatalf("write invalid: %v", err)
	}
	for _, line := range []string{`{"msg":"one"}`, `{"msg":"two"}`} {
		if _, err := st.Write([]byte(line)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	got := st.Recent(1)
	if len(got) != 1 || string(got[0]) != `{"msg":"two"}` {
		t.Fatalf("unexpected recent record: %q", got)
	}
}

func TestStoreObserver(t *testing.T) {
	st := NewStore(2)
	var got []string
	st.SetObserver(func(record json.RawMessage) {
		got = append(got, string(record))
	})
	if _, err := st.Write([]byte("not json")); err != nil {
		t.Fatalf("write invalid: %v", err)
	}
	for _, line := range []string{`{"msg":"one"}`, `{"msg":"two"}`, `{"msg":"three"}`} {
		if _, err := st.Write([]byte(line)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	want := []string{`{"msg":"one"}`, `{"msg":"two"}`, `{"msg":"three"}`}
	if len(got) != len(want) {
		t.Fatalf("observer records = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("observer record %d = %q, want %q", i, got[i], want[i])
		}
	}
}
