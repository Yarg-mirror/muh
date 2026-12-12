package envelope

import (
	"bytes"
	"encoding/hex"
	"net"
	"strings"
	"testing"
	"time"
)

// Golden vectors pin the v1 wire format. Any change here is a protocol break;
// regenerate only with a version bump. Values captured from the pre-refactor
// encoder.

func TestGoldenFingerprint(t *testing.T) {
	want, err := hex.DecodeString("6809520dda99f7e7a03ee2987eed2fbb")
	if err != nil {
		t.Fatal(err)
	}
	got := Fingerprint("127.0.0.1:34568")
	if !bytes.Equal(got[:], want) {
		t.Fatalf("Fingerprint = %x, want %x", got, want)
	}
}

func goldenMsgEnvelope() *Envelope {
	e := New(MSG)
	e.Timestamp = time.Unix(1700000000, 123456789).UTC()
	e.Seq = 42
	e.SenderID = Fingerprint("alice")
	e.RecipientID = Fingerprint("bob")
	e.Nonce = [12]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	e.Payload = []byte("hello")
	return e
}

const goldenMsgHex = "55434854010300002bd806c97f0e00af1a1fc3328fa763a981b637d8fcd2c6da6359e6963113a11717979cfe3d85cd15000000000000002a0102030405060708090a0b0c0005523ba6c20eef0da581be761128bcc4a5ab1e7249682861008756f51cf0766c6168656c6c6f"

func TestGoldenMarshalBinary(t *testing.T) {
	data, err := goldenMsgEnvelope().MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(data); got != goldenMsgHex {
		t.Fatalf("MarshalBinary = %s, want %s", got, goldenMsgHex)
	}
	raw, err := hex.DecodeString(goldenMsgHex)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Envelope
	if err := decoded.UnmarshalBinary(raw); err != nil {
		t.Fatal(err)
	}
	if err := decoded.ValidateBinary(); err != nil {
		t.Fatalf("golden ValidateBinary: %v", err)
	}
	if decoded.Type != MSG || string(decoded.Payload) != "hello" || decoded.Seq != 42 {
		t.Fatalf("decoded = %+v", decoded)
	}
}

func TestGoldenPayloadCodecs(t *testing.T) {
	hello, err := EncodeHelloObserved(NodeModeNode, "alice", 7, make([]byte, 32), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(hello); got != "00050007616c696365"+strings.Repeat("00", 32) {
		t.Fatalf("EncodeHello = %s", got)
	}
	pong, err := EncodePongObserved(time.Unix(1700000000, 0), 3, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(pong); got != "17979cfe362a00000003" {
		t.Fatalf("EncodePong = %s", got)
	}
	peers, err := EncodePeerList(9, []*net.UDPAddr{
		{IP: net.IPv4(127, 0, 0, 1), Port: 34568},
		{IP: net.ParseIP("2001:db8::1"), Port: 8080},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "0009020487087f000001061f9020010db8000000000000000000000001"
	if got := hex.EncodeToString(peers); got != want {
		t.Fatalf("EncodePeerList = %s, want %s", got, want)
	}
}

func FuzzUnmarshalBinary(f *testing.F) {
	raw, _ := hex.DecodeString(goldenMsgHex)
	f.Add(raw)
	f.Add([]byte{})
	f.Add([]byte("UCHT"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var e Envelope
		if err := e.UnmarshalBinary(data); err != nil {
			return
		}
		_ = e.ValidateBinary() // must not panic either way
	})
}

func FuzzDecodeHello(f *testing.F) {
	f.Add([]byte{0, 5, 0, 7, 'a', 'l', 'i', 'c', 'e'})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		body, err := DecodeHello(data)
		if err != nil {
			return
		}
		if _, err := EncodeHelloObserved(body.Mode, body.Name, body.PeerCount, body.PubKey, body.Observed); err != nil {
			t.Fatalf("decoded hello does not re-encode: mode=%q name=%q count=%d err=%v", body.Mode, body.Name, body.PeerCount, err)
		}
	})
}

func FuzzDecodePeerList(f *testing.F) {
	f.Add([]byte{0, 0, 0})
	f.Add([]byte{0, 9, 1, 4, 0x87, 0x08, 127, 0, 0, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		total, addrs, err := DecodePeerList(data)
		if err != nil {
			return
		}
		if _, err := EncodePeerList(total, addrs); err != nil {
			t.Fatalf("decoded peers do not re-encode: total=%d addrs=%v err=%v", total, addrs, err)
		}
	})
}
