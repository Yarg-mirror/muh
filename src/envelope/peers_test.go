package envelope

import (
	"net"
	"testing"
)

func TestPeerListRoundTrip(t *testing.T) {
	addrs := []*net.UDPAddr{
		{IP: net.IPv4(127, 0, 0, 1), Port: 34568},
		{IP: net.ParseIP("::1"), Port: 34569},
		{IP: net.ParseIP("192.168.1.10"), Port: 65535},
	}
	payload, err := EncodePeerList(200, addrs)
	if err != nil {
		t.Fatalf("EncodePeerList: %v", err)
	}
	total, got, err := DecodePeerList(payload)
	if err != nil {
		t.Fatalf("DecodePeerList: %v", err)
	}
	if total != 200 {
		t.Fatalf("total = %d, want 200", total)
	}
	if len(got) != len(addrs) {
		t.Fatalf("decoded %d addresses, want %d", len(got), len(addrs))
	}
	for i := range addrs {
		if got[i].String() != addrs[i].String() {
			t.Fatalf("address %d = %s, want %s", i, got[i], addrs[i])
		}
	}
}

func TestPeerListSize(t *testing.T) {
	addrs := make([]*net.UDPAddr, MaxSharedPeers)
	for i := range addrs {
		addrs[i] = &net.UDPAddr{IP: net.ParseIP("2001:db8::1"), Port: 34568}
	}
	payload, err := EncodePeerList(200, addrs)
	if err != nil {
		t.Fatalf("EncodePeerList: %v", err)
	}
	if len(payload) != 3+MaxSharedPeers*19 {
		t.Fatalf("payload = %d bytes, want %d", len(payload),
			3+MaxSharedPeers*19)
	}
	if len(payload) > BinaryMaxPayload {
		t.Fatalf("payload exceeds %d bytes", BinaryMaxPayload)
	}
}

func TestPeerListLimit(t *testing.T) {
	addrs := make([]*net.UDPAddr, MaxSharedPeers+1)
	for i := range addrs {
		addrs[i] = &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 34568}
	}
	if _, err := EncodePeerList(1, addrs); err == nil {
		t.Fatal("list above MaxSharedPeers must not encode")
	}
	if _, err := EncodePeerList(1, []*net.UDPAddr{{Port: 1}}); err == nil {
		t.Fatal("address without IP must not encode")
	}
	for _, port := range []int{-1, 0, 65536} {
		addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
		if _, err := EncodePeerList(1, []*net.UDPAddr{addr}); err == nil {
			t.Fatalf("port %d must not encode", port)
		}
	}

	payload := []byte{0, 1, MaxSharedPeers + 1}
	if _, _, err := DecodePeerList(payload); err == nil {
		t.Fatal("list above MaxSharedPeers must not decode")
	}
}

func TestPeerListMalformed(t *testing.T) {
	valid, err := EncodePeerList(1, []*net.UDPAddr{
		{IP: net.IPv4(127, 0, 0, 1), Port: 34568},
	})
	if err != nil {
		t.Fatalf("EncodePeerList: %v", err)
	}
	cases := map[string][]byte{
		"short":     {},
		"truncated": valid[:len(valid)-1],
		"trailing":  append(append([]byte{}, valid...), 0),
		"family":    {0, 1, 1, 9, 0, 1, 1, 2, 3, 4},
		"port_zero": {0, 1, 1, 4, 0, 0, 127, 0, 0, 1},
	}
	for name, payload := range cases {
		if _, _, err := DecodePeerList(payload); err == nil {
			t.Fatalf("%s: DecodePeerList should fail", name)
		}
	}
}
