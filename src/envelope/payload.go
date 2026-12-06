package envelope

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// MaxNameSize is the maximum node-name size in bytes.
const MaxNameSize = 16

// Node modes carried by HELLO payloads.
const (
	ModeNode uint8 = iota
	ModeHeadless
)

// Reject reasons carried by REJECT payloads.
const (
	RejectUnknownPeer uint8 = iota
	// RejectFull means the receiver already has maxPeers connected peers.
	RejectFull
)

// HELLO payload: [mode u8][name_len u8][peer_count u16][name bytes].
const helloHeaderSize = 4

// EncodeHello builds a HELLO or HELLO_ACK payload.
func EncodeHello(mode, name string, peerCount int) ([]byte, error) {
	b, err := modeByte(mode)
	if err != nil {
		return nil, err
	}
	if len(name) > MaxNameSize {
		return nil, fmt.Errorf("name exceeds %d bytes", MaxNameSize)
	}
	if !utf8.ValidString(name) {
		return nil, errors.New("name must be valid UTF-8")
	}
	count, err := peerCountU16(peerCount)
	if err != nil {
		return nil, err
	}
	out := make([]byte, helloHeaderSize+len(name))
	out[0] = b
	out[1] = byte(len(name))
	binary.BigEndian.PutUint16(out[2:4], count)
	copy(out[helloHeaderSize:], name)
	return out, nil
}

// DecodeHello parses a HELLO or HELLO_ACK payload.
func DecodeHello(payload []byte) (mode, name string, peerCount int, err error) {
	if len(payload) < helloHeaderSize {
		return "", "", 0, fmt.Errorf("hello payload too short: %d bytes",
			len(payload))
	}
	nameLen := int(payload[1])
	if nameLen > MaxNameSize {
		return "", "", 0, fmt.Errorf("hello name exceeds %d bytes", MaxNameSize)
	}
	if len(payload) != helloHeaderSize+nameLen {
		return "", "", 0, fmt.Errorf("hello length %d does not match name %d",
			len(payload), nameLen)
	}
	mode, err = modeName(payload[0])
	if err != nil {
		return "", "", 0, err
	}
	peerCount = int(binary.BigEndian.Uint16(payload[2:4]))
	name = string(payload[helloHeaderSize:])
	if !utf8.ValidString(name) {
		return "", "", 0, errors.New("hello name must be valid UTF-8")
	}
	return mode, name, peerCount, nil
}

func modeByte(mode string) (uint8, error) {
	switch mode {
	case "node":
		return ModeNode, nil
	case "headless":
		return ModeHeadless, nil
	}
	return 0, fmt.Errorf("invalid hello mode %q", mode)
}

func modeName(b uint8) (string, error) {
	switch b {
	case ModeNode:
		return "node", nil
	case ModeHeadless:
		return "headless", nil
	}
	return "", fmt.Errorf("invalid hello mode %d", b)
}

const pongPayloadSize = 10

// EncodePong builds a PONG payload with the ping timestamp and peer count.
func EncodePong(t time.Time, peerCount int) ([]byte, error) {
	count, err := peerCountU16(peerCount)
	if err != nil {
		return nil, err
	}
	out := make([]byte, pongPayloadSize)
	binary.BigEndian.PutUint64(out, uint64(t.UTC().UnixNano()))
	binary.BigEndian.PutUint16(out[8:], count)
	return out, nil
}

// DecodePong parses a PONG payload.
func DecodePong(payload []byte) (time.Time, int, error) {
	if len(payload) != pongPayloadSize {
		return time.Time{}, 0, fmt.Errorf(
			"pong payload must be %d bytes, got %d",
			pongPayloadSize, len(payload))
	}
	t := time.Unix(0, int64(binary.BigEndian.Uint64(payload))).UTC()
	return t, int(binary.BigEndian.Uint16(payload[8:])), nil
}

func peerCountU16(peerCount int) (uint16, error) {
	if peerCount < 0 || peerCount > 0xffff {
		return 0, fmt.Errorf("invalid peer count %d", peerCount)
	}
	return uint16(peerCount), nil
}

// EncodeAck builds a MSG_ACK payload from a hex checksum.
func EncodeAck(checksum string) ([]byte, error) {
	raw, err := hex.DecodeString(checksum)
	if err != nil {
		return nil, fmt.Errorf("decode ack checksum: %w", err)
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("ack checksum must be 32 bytes, got %d", len(raw))
	}
	return raw, nil
}

// DecodeAck parses a MSG_ACK payload and returns the hex checksum.
func DecodeAck(payload []byte) (string, error) {
	if len(payload) != 32 {
		return "", fmt.Errorf("ack payload must be 32 bytes, got %d",
			len(payload))
	}
	return hex.EncodeToString(payload), nil
}

// EncodeReject builds a REJECT payload.
func EncodeReject(reason uint8) ([]byte, error) {
	if reason > RejectFull {
		return nil, fmt.Errorf("invalid reject reason %d", reason)
	}
	return []byte{reason}, nil
}

// DecodeReject parses a REJECT payload.
func DecodeReject(payload []byte) (uint8, error) {
	if len(payload) != 1 {
		return 0, fmt.Errorf("reject payload must be 1 byte, got %d",
			len(payload))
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
		return "unknown"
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
		return nonce, fmt.Errorf("endpoint query must be %d bytes, got %d",
			EndpointNonceSize, len(payload))
	}
	copy(nonce[:], payload)
	return nonce, nil
}

// EncodeEndpointReply builds a discovery response payload.
func EncodeEndpointReply(nonce [EndpointNonceSize]byte, endpoint string) ([]byte, error) {
	if endpoint == "" || len(endpoint) > MaxEndpointSize {
		return nil, fmt.Errorf("invalid endpoint length %d", len(endpoint))
	}
	out := make([]byte, EndpointNonceSize+len(endpoint))
	copy(out, nonce[:])
	copy(out[EndpointNonceSize:], endpoint)
	return out, nil
}

// DecodeEndpointReply parses a discovery response payload.
func DecodeEndpointReply(payload []byte) ([EndpointNonceSize]byte, string, error) {
	var nonce [EndpointNonceSize]byte
	if len(payload) <= EndpointNonceSize {
		return nonce, "", fmt.Errorf("endpoint reply too short: %d bytes",
			len(payload))
	}
	copy(nonce[:], payload[:EndpointNonceSize])
	endpoint := string(payload[EndpointNonceSize:])
	if len(endpoint) > MaxEndpointSize {
		return nonce, "", fmt.Errorf("endpoint exceeds %d bytes", MaxEndpointSize)
	}
	return nonce, endpoint, nil
}
