package envelope

import (
	"crypto/sha256"
	"fmt"
)

// Reject reasons carried by REJECT payloads.
const (
	RejectUnknownPeer = 0
	RejectFull        = 1
	// RejectUnknownSender marks a node without message storage refusing
	// a message it cannot keep (code 2).
	RejectUnknownSender = 2
	// RejectContactRefused marks a refused contact offer: the
	// requester silently drops its outgoing row (code 3).
	RejectContactRefused = 3

	// RejectUserUnauthenticated marks a message rejected because
	// the recipient's user identity is not yet authenticated (code 4).
	RejectUserUnauthenticated = 4
)

// EncodeAck builds a MSG_ACK payload from a checksum.
func EncodeAck(checksum Checksum) []byte {
	return checksum[:]
}

// DecodeAck parses a MSG_ACK payload and returns its checksum.
func DecodeAck(payload []byte) (Checksum, error) {
	if len(payload) != sha256.Size {
		return Checksum{}, fmt.Errorf("ack payload must be %d bytes, got %d", sha256.Size, len(payload))
	}
	var checksum Checksum
	copy(checksum[:], payload)
	return checksum, nil
}

func EncodeReject(reason uint8) ([]byte, error) {
	if reason > RejectUserUnauthenticated {
		return nil, fmt.Errorf("unknown reject reason %d", reason)
	}
	return []byte{reason}, nil
}

func DecodeReject(payload []byte) (uint8, error) {
	if len(payload) != 1 {
		return 0, fmt.Errorf("reject payload must be 1 byte, got %d", len(payload))
	}
	if payload[0] > RejectUserUnauthenticated {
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
	case RejectContactRefused:
		return "contact_refused"
	case RejectUserUnauthenticated:
		return "user_unauthenticated"
	default:
		return fmt.Sprintf("unknown(%d)", reason)
	}
}
