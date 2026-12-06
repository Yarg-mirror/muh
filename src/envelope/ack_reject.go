package envelope

import (
	"encoding/hex"
	"fmt"
)

// Reject reasons carried by REJECT payloads.
const (
	RejectUnknownPeer = 0
	RejectFull        = 1
)

// EncodeAck builds a MSG_ACK payload from a hex checksum.
func EncodeAck(checksum string) ([]byte, error) {
	checksumBytes, err := hex.DecodeString(checksum)
	if err != nil {
		return nil, fmt.Errorf("decode checksum: %w", err)
	}
	if len(checksumBytes) != 32 {
		return nil, fmt.Errorf("checksum must be 32 bytes, got %d", len(checksumBytes))
	}
	return checksumBytes, nil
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
