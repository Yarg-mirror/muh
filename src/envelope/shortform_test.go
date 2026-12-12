package envelope

import "testing"

func TestHelloRequiresPublicKey(t *testing.T) {
	if _, err := EncodeHelloObserved(NodeModeNode, "alice", 0, nil, ""); err == nil {
		t.Fatal("encoding HELLO without public key must fail")
	}
	short := []byte{0, 5, 0, 0, 'a', 'l', 'i', 'c', 'e'}
	if _, _, _, _, _, err := DecodeHello(short); err == nil {
		t.Fatal("decoding legacy short-form HELLO must fail")
	}
}
