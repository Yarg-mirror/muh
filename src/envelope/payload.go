package envelope

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"encoding/hex"
)

// Reject reasons carried by REJECT payloads.
const (
	RejectUnknownPeer = 0
	RejectFull        = 1
)

const pongPayloadSize = 10

// EncodePong builds a PONG payload with the ping timestamp and peer count.
func EncodePong(t time.Time, peerCount int) ([]byte, error) {
	count, err := peerCountU16(peerCount)
	if err != nil {
		return nil, err
	}
	out := make([]byte, pongPayloadSize)
	binary.BigEndian.PutUint64(out[0:8], uint64(t.UnixNano()))
	binary.BigEndian.PutUint16(out[8:10], count)
	return out, nil
}

// DecodePong parses a PONG payload.
func DecodePong(payload []byte) (time.Time, int, error) {
	if len(payload) != pongPayloadSize {
		return time.Time{}, 0, errors.New("invalid PONG payload size")
	}
	ts := int64(binary.BigEndian.Uint64(payload[0:8]))
	count := int(binary.BigEndian.Uint16(payload[8:10]))
	return time.Unix(0, ts).UTC(), count, nil
}

// EncodeAck builds a MSG_ACK payload from a hex checksum.
func EncodeAck(checksum string) ([]byte, error) {
	b, err := hex.DecodeString(checksum)
	if err != nil {
		return nil, fmt.Errorf("decode checksum: %w", err)
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("checksum must be 32 bytes, got %d", len(b))
	}
	return b, nil
}

// DecodeAck parses a MSG_ACK payload and returns the hex checksum.
func DecodeAck(payload []byte) (string, error) {
	if len(payload) != 32 {
		return "", fmt.Errorf("ack payload must be 32 bytes, got %d", len(payload))
	}
	return hex.EncodeToString(payload), nil
}

// EncodeReject builds a REJECT payload.
func EncodeReject(reason uint8) ([]byte, error) {
	if reason > RejectFull {
		return nil, fmt.Errorf("unknown reject reason %d", reason)
	}
	return []byte{reason}, nil
}

// DecodeReject parses a REJECT payload.
func DecodeReject(payload []byte) (uint8, error) {
	if len(payload) != 1 {
		return 0, fmt.Errorf("reject payload must be 1 byte, got %d", len(payload))
	}
	if payload[0] > RejectFull {
		return 0, fmt.Errorf("invalid reject reason %d", payload[0])
	}
	return payload[0], nil
}

// RejectReasonName returns the log name of a reject reason.
func RejectReasonName(reason uint8) string {
	switch reason {
	case RejectUnknownPeer:
		return "unknown_peer"
	case RejectFull:
		return "full"
	default:
		return fmt.Sprintf("unknown(%d)", reason)
	}
}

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