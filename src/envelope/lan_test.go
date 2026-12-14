package envelope

import (
	"net"
	"net/netip"
	"strings"
	"testing"
)

func lanCandidate(ip string, port uint16) netip.AddrPort {
	return netip.AddrPortFrom(netip.MustParseAddr(ip), port)
}

func TestHelloObservedWithLanCandidatesRoundTrip(t *testing.T) {
	candidates := []netip.AddrPort{
		lanCandidate("192.168.1.20", 34568),
		lanCandidate("10.0.0.8", 34568),
	}
	payload, err := EncodeHelloObserved(NodeModeNode, "alice", 3,
		make([]byte, 32), "203.0.113.7:34568", candidates)
	if err != nil {
		t.Fatalf("EncodeHelloObserved: %v", err)
	}
	body, err := DecodeHello(payload)
	if err != nil {
		t.Fatalf("DecodeHello: %v", err)
	}
	if body.Observed != "203.0.113.7:34568" {
		t.Fatalf("observed = %q, want 203.0.113.7:34568", body.Observed)
	}
	if len(body.Candidates) != 2 ||
		body.Candidates[0] != candidates[0] ||
		body.Candidates[1] != candidates[1] {
		t.Fatalf("candidates = %v, want %v", body.Candidates, candidates)
	}
}

func TestHelloLegacyObservedStillDecodes(t *testing.T) {
	payload, err := EncodeHelloObserved(NodeModeNode, "alice", 3,
		make([]byte, 32), "203.0.113.7:34568", nil)
	if err != nil {
		t.Fatalf("EncodeHelloObserved: %v", err)
	}
	body, err := DecodeHello(payload)
	if err != nil {
		t.Fatalf("DecodeHello: %v", err)
	}
	if body.Observed != "203.0.113.7:34568" || len(body.Candidates) != 0 {
		t.Fatalf("body = %+v, want observed only", body)
	}
}

func TestHelloCandidatesTruncatedSectionIgnored(t *testing.T) {
	payload, err := EncodeHelloObserved(NodeModeNode, "alice", 3,
		make([]byte, 32), "203.0.113.7:34568",
		[]netip.AddrPort{lanCandidate("192.168.1.20", 34568)})
	if err != nil {
		t.Fatalf("EncodeHelloObserved: %v", err)
	}
	body, err := DecodeHello(payload[:len(payload)-3])
	if err != nil {
		t.Fatalf("DecodeHello truncated: %v", err)
	}
	if body.Observed != "203.0.113.7:34568" || len(body.Candidates) != 0 {
		t.Fatalf("body = %+v, want observed kept, candidates ignored", body)
	}
}

func TestEncodeHelloObservedRejectsOversizeSuffix(t *testing.T) {
	candidates := []netip.AddrPort{
		lanCandidate("192.168.1.20", 34568),
		lanCandidate("192.168.1.21", 34568),
		lanCandidate("192.168.1.22", 34568),
		lanCandidate("192.168.1.23", 34568),
	}
	_, err := EncodeHelloObserved(NodeModeNode, "alice", 3,
		make([]byte, 32), strings.Repeat("1", 40), candidates)
	if err == nil {
		t.Fatalf("expected oversize suffix error")
	}
}

func TestPeerListLanRoundTrip(t *testing.T) {
	entries := []PeerLanEntry{
		{
			Addr:       &net.UDPAddr{IP: net.ParseIP("203.0.113.7"), Port: 34568},
			Candidates: []*net.UDPAddr{{IP: net.ParseIP("192.168.1.20"), Port: 34568}},
		},
		{
			Addr:       &net.UDPAddr{IP: net.ParseIP("198.51.100.9"), Port: 34568},
			Candidates: nil,
		},
	}
	payload, err := EncodePeerListLan(7, entries)
	if err != nil {
		t.Fatalf("EncodePeerListLan: %v", err)
	}
	total, decoded, err := DecodePeerListLan(payload)
	if err != nil {
		t.Fatalf("DecodePeerListLan: %v", err)
	}
	if total != 7 || len(decoded) != 2 {
		t.Fatalf("total=%d entries=%d, want 7 and 2", total, len(decoded))
	}
	if decoded[0].Addr.String() != "203.0.113.7:34568" ||
		len(decoded[0].Candidates) != 1 ||
		decoded[0].Candidates[0].String() != "192.168.1.20:34568" {
		t.Fatalf("entry 0 = %+v", decoded[0])
	}
	if decoded[1].Addr.String() != "198.51.100.9:34568" ||
		len(decoded[1].Candidates) != 0 {
		t.Fatalf("entry 1 = %+v", decoded[1])
	}
}

func TestPeerListLanRejectsTrailingBytes(t *testing.T) {
	payload, err := EncodePeerListLan(1, []PeerLanEntry{
		{Addr: &net.UDPAddr{IP: net.ParseIP("203.0.113.7"), Port: 34568}},
	})
	if err != nil {
		t.Fatalf("EncodePeerListLan: %v", err)
	}
	if _, _, err := DecodePeerListLan(append(payload, 0xFF)); err == nil {
		t.Fatalf("expected trailing bytes error")
	}
}

func TestEncodePeerListLanRejectsTooManyCandidates(t *testing.T) {
	candidates := make([]*net.UDPAddr, MaxLanCandidates+1)
	for index := range candidates {
		candidates[index] = &net.UDPAddr{
			IP: net.ParseIP("192.168.1.20"), Port: 34568,
		}
	}
	_, err := EncodePeerListLan(1, []PeerLanEntry{
		{
			Addr:       &net.UDPAddr{IP: net.ParseIP("203.0.113.7"), Port: 34568},
			Candidates: candidates,
		},
	})
	if err == nil {
		t.Fatalf("expected too many candidates error")
	}
}
