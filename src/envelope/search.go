package envelope

import "fmt"

// SearchFingerprintSize is the fingerprint length carried by SEARCH_PEER
// and SEARCH_PEER_ACK payloads.
const SearchFingerprintSize = 16

// EncodeSearchPeer builds a SEARCH_PEER payload for a key fingerprint.
func EncodeSearchPeer(fingerprint [SearchFingerprintSize]byte) []byte {
	out := make([]byte, SearchFingerprintSize)
	copy(out, fingerprint[:])
	return out
}

// DecodeSearchPeer parses a SEARCH_PEER payload.
func DecodeSearchPeer(payload []byte) ([SearchFingerprintSize]byte, error) {
	var fingerprint [SearchFingerprintSize]byte
	if len(payload) != SearchFingerprintSize {
		return fingerprint, fmt.Errorf("search payload must be %d bytes, got %d",
			SearchFingerprintSize, len(payload))
	}
	copy(fingerprint[:], payload)
	return fingerprint, nil
}

// EncodeSearchPeerAck builds a SEARCH_PEER_ACK payload: fingerprint plus
// an optional endpoint text (empty when the responder does not know it).
func EncodeSearchPeerAck(
	fingerprint [SearchFingerprintSize]byte, endpoint string,
) ([]byte, error) {
	if len(endpoint) > MaxObservedSize {
		return nil, fmt.Errorf("search endpoint exceeds %d bytes", MaxObservedSize)
	}
	out := make([]byte, SearchFingerprintSize+len(endpoint))
	copy(out, fingerprint[:])
	copy(out[SearchFingerprintSize:], endpoint)
	return out, nil
}

// DecodeSearchPeerAck parses a SEARCH_PEER_ACK payload. An oversized
// endpoint suffix is rejected.
func DecodeSearchPeerAck(payload []byte) ([SearchFingerprintSize]byte, string, error) {
	var fingerprint [SearchFingerprintSize]byte
	if len(payload) < SearchFingerprintSize {
		return fingerprint, "", fmt.Errorf("search ack payload too short: %d bytes",
			len(payload))
	}
	copy(fingerprint[:], payload[:SearchFingerprintSize])
	suffix := payload[SearchFingerprintSize:]
	if len(suffix) > MaxObservedSize {
		return fingerprint, "", fmt.Errorf("search endpoint exceeds %d bytes", MaxObservedSize)
	}
	return fingerprint, string(suffix), nil
}
