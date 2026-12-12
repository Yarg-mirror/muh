package envelope

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Reject reasons carried by REJECT payloads.
const (
	RejectUnknownPeer = 0
	RejectFull        = 1
	// RejectUnknownSender marks a node without message storage refusing
	// a message it cannot keep (code 2).
	RejectUnknownSender = 2
)

// EncodeAck builds a MSG_ACK payload from a hex checksum.
func EncodeAck(checksum string) ([]byte, error) {
	sum, err := decodeChecksumHex(checksum)
	if err != nil {
		return nil, err
	}
	return sum[:], nil
}

// DecodeAck parses a MSG_ACK payload and returns the hex checksum.
func DecodeAck(payload []byte) (string, error) {
	if len(payload) != sha256.Size {
		return "", fmt.Errorf("ack payload must be %d bytes, got %d", sha256.Size, len(payload))
	}
	return hex.EncodeToString(payload), nil
}

func EncodeReject(reason uint8) ([]byte, error) {
	if reason > RejectUnknownSender {
		return nil, fmt.Errorf("unknown reject reason %d", reason)
	}
	return []byte{reason}, nil
}

func DecodeReject(payload []byte) (uint8, error) {
	if len(payload) != 1 {
		return 0, fmt.Errorf("reject payload must be 1 byte, got %d", len(payload))
	}
	if payload[0] > RejectUnknownSender {
		return 0, fmt.Errorf("invalid reject reason %d", payload[0])
	}
	return payload[0], nil
}

// RejectReasonName returns the log name of a reject reason.
func RejectReasonName(reason uint8) string {
	switch reason {
	case RejectUnknownPeer:
		return "unknown_peer"
	case RejectUnknownSender:
		return "unknown_sender"
	case RejectFull:
		return "full"
	default:
		return fmt.Sprintf("unknown(%d)", reason)
	}
}
