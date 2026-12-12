package store_test

import (
	"encoding/hex"
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/store"
)

func seqRecord(t *testing.T, messageStore *store.Store, senderID, recipientID [16]byte, seq uint64, text string) {
	t.Helper()
	env := envelope.New(envelope.MSG)
	env.Payload = []byte(text)
	env.Seq = seq
	env.SenderID = senderID
	env.RecipientID = recipientID
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, _, err := messageStore.Record("alice", "bob", text, env.Checksum.Hex(), "", raw); err != nil {
		t.Fatalf("record: %v", err)
	}
}

func TestOutgoingSeqsGroupsMaxByRecipientAndSender(t *testing.T) {
	messageStore, err := store.Open(filepath.Join(t.TempDir(), "seed.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()

	var alphaID, bravoID [16]byte
	copy(alphaID[:], []byte("alpha-id-012345"))
	copy(bravoID[:], []byte("bravo-id-012345"))
	alphaHex := hex.EncodeToString(alphaID[:])
	bravoHex := hex.EncodeToString(bravoID[:])

	seqRecord(t, messageStore, alphaID, bravoID, 3, "one")
	seqRecord(t, messageStore, alphaID, bravoID, 7, "two")
	// Incoming row for alpha as recipient: bravo's counter, must not pollute alpha's outgoing maxima.
	env := envelope.New(envelope.MSG)
	env.Payload = []byte("incoming")
	env.Seq = 99
	env.SenderID = bravoID
	env.RecipientID = alphaID
	raw, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal incoming: %v", err)
	}
	if _, _, err := messageStore.RecordIncoming(store.IncomingMessage{
		SenderID: bravoHex, RecipientID: alphaHex, Sender: "bob", Recipient: "alice",
		Message: "incoming", Checksum: env.Checksum.Hex(), RawEnvelope: raw,
	}); err != nil {
		t.Fatalf("record incoming: %v", err)
	}

	alphaSeqs, err := messageStore.OutgoingSeqs(alphaHex)
	if err != nil {
		t.Fatalf("OutgoingSeqs(alpha): %v", err)
	}
	if len(alphaSeqs) != 1 || alphaSeqs[bravoHex] != 7 {
		t.Fatalf("OutgoingSeqs(alpha) = %v, want {%s:7}", alphaSeqs, bravoHex)
	}
	bravoSeqs, err := messageStore.OutgoingSeqs(bravoHex)
	if err != nil {
		t.Fatalf("OutgoingSeqs(bravo): %v", err)
	}
	if len(bravoSeqs) != 1 || bravoSeqs[alphaHex] != 99 {
		t.Fatalf("OutgoingSeqs(bravo) = %v, want {%s:99}", bravoSeqs, alphaHex)
	}
}
