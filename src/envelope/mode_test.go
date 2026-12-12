package envelope

import "testing"

func TestNodeModeString(t *testing.T) {
	cases := []struct {
		mode NodeMode
		text string
	}{
		{mode: NodeModeNode, text: "node"},
		{mode: NodeModeHeadless, text: "headless"},
		{mode: NodeModeUnknown, text: ""},
	}
	for _, tc := range cases {
		if got := tc.mode.String(); got != tc.text {
			t.Fatalf("NodeMode(%d).String() = %q, want %q", tc.mode, got, tc.text)
		}
	}
	if _, err := EncodeHelloObserved(NodeMode(99), "alice", 0, nil, ""); err == nil {
		t.Fatal("EncodeHelloObserved with unknown mode must fail")
	}
}

func TestHelloModeRoundTripTyped(t *testing.T) {
	payload, err := EncodeHelloObserved(NodeModeHeadless, "alice", 3, make([]byte, 32), "")
	if err != nil {
		t.Fatalf("EncodeHelloObserved: %v", err)
	}
	body, err := DecodeHello(payload)
	if err != nil {
		t.Fatalf("DecodeHello: %v", err)
	}
	if body.Mode != NodeModeHeadless || body.Name != "alice" || body.PeerCount != 3 {
		t.Fatalf("decoded = %v,%q,%d, want headless/alice/3", body.Mode, body.Name, body.PeerCount)
	}
}
