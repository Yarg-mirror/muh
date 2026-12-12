package envelope

import "testing"

func TestNodeModeStringAndParse(t *testing.T) {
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
		if tc.mode == NodeModeUnknown {
			continue
		}
		parsed, err := ParseNodeMode(tc.text)
		if err != nil || parsed != tc.mode {
			t.Fatalf("ParseNodeMode(%q) = %v,%v, want %v", tc.text, parsed, err, tc.mode)
		}
	}
	if _, err := ParseNodeMode("bogus"); err == nil {
		t.Fatal("ParseNodeMode(bogus) must fail")
	}
	if _, err := EncodeHello(NodeMode(99), "alice", 0, nil); err == nil {
		t.Fatal("EncodeHello with unknown mode must fail")
	}
}

func TestHelloModeRoundTripTyped(t *testing.T) {
	payload, err := EncodeHello(ModeHeadless, "alice", 3, nil)
	if err != nil {
		t.Fatalf("EncodeHello: %v", err)
	}
	mode, name, peerCount, _, _, err := DecodeHello(payload)
	if err != nil {
		t.Fatalf("DecodeHello: %v", err)
	}
	if mode != ModeHeadless || name != "alice" || peerCount != 3 {
		t.Fatalf("decoded = %v,%q,%d, want headless/alice/3", mode, name, peerCount)
	}
}
