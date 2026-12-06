package envelope

import (
	"errors"
	"fmt"
)


// EndpointNonceSize is the random nonce size of endpoint discovery messages.
const EndpointNonceSize = 16

// MaxEndpointSize bounds the textual endpoint in an ENDPOINT_REPLY.
const MaxEndpointSize = 128

// EncodeEndpointQuery builds a discovery request payload.
func EncodeEndpointQuery(nonce [EndpointNonceSize]byte) []byte {
	return append([]byte(nil), nonce[:]...)
}

// DecodeEndpointQuery parses a discovery request payload.
func DecodeEndpointQuery(payload []byte) ([EndpointNonceSize]byte, error) {
	var nonce [EndpointNonceSize]byte
	if len(payload) != EndpointNonceSize {
		return nonce, fmt.Errorf("endpoint query payload must be %d bytes, got %d", EndpointNonceSize, len(payload))
	}
	copy(nonce[:], payload)
	return nonce, nil
}

// EncodeEndpointReply builds a discovery response payload.
func EncodeEndpointReply(nonce [EndpointNonceSize]byte, endpoint string) ([]byte, error) {
	if endpoint == "" {
		return nil, errors.New("endpoint must not be empty")
	}
	if len(endpoint) > MaxEndpointSize {
		return nil, fmt.Errorf("endpoint exceeds %d bytes", MaxEndpointSize)
	}
	out := make([]byte, EndpointNonceSize+len(endpoint))
	copy(out[:EndpointNonceSize], nonce[:])
	copy(out[EndpointNonceSize:], endpoint)
	return out, nil
}

// DecodeEndpointReply parses a discovery response payload.
func DecodeEndpointReply(payload []byte) ([EndpointNonceSize]byte, string, error) {
	var nonce [EndpointNonceSize]byte
	if len(payload) < EndpointNonceSize {
		return nonce, "", errors.New("endpoint reply payload too short")
	}
	copy(nonce[:], payload[:EndpointNonceSize])
	endpoint := string(payload[EndpointNonceSize:])
	if endpoint == "" {
		return nonce, "", errors.New("endpoint must not be empty")
	}
	if len(endpoint) > MaxEndpointSize {
		return nonce, "", fmt.Errorf("endpoint exceeds %d bytes", MaxEndpointSize)
	}
	return nonce, endpoint, nil
}

// peerCountU16 converts a peer count to uint16, erroring on overflow.
func peerCountU16(peerCount int) (uint16, error) {
	if peerCount < 0 || peerCount > 65535 {
		return 0, fmt.Errorf("peer count %d out of uint16 range", peerCount)
	}
	return uint16(peerCount), nil
}