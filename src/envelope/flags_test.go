package envelope

import "testing"

func TestUnknownEnvelopeFlagsRejected(t *testing.T) {
	env := New(PING)
	data, err := env.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	data[offFlags] |= 0x02
	var decoded Envelope
	if err := decoded.UnmarshalBinary(data); err == nil {
		t.Fatal("decode with unknown flag bit must fail")
	}

	bad := New(PING)
	bad.Flags = 0x80
	if _, err := bad.MarshalBinary(); err == nil {
		t.Fatal("marshal with unknown flag bit must fail")
	}
}
