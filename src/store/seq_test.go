package store_test

import (
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/store"
)

func TestRecordStoresEnvelopeSequence(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "seq.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()

	env := envelope.New(envelope.MSG)
	env.Payload = []byte("seq")
	env.Seq = 7
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, _, err := messageStore.Record("alice", "bob", "seq", env.Checksum.Hex(), "", raw); err != nil {
		t.Fatalf("record: %v", err)
	}
	msgs, err := messageStore.Messages(0, 0)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("messages = %v err=%v", msgs, err)
	}
	if msgs[0].Seq != 7 {
		t.Fatalf("seq = %d, want 7", msgs[0].Seq)
	}
}
