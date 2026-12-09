package envelope

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unicode/utf8"
)

// MaxNameSize is the maximum node-name size in bytes.
const MaxNameSize = 16

// Node modes carried by HELLO payloads.
const (
	ModeNode     = "node"
	ModeHeadless = "headless"
)

// HELLO payload: [mode u8][name_len u8][peer_count u16][name bytes].
const helloHeaderSize = 4

const (
	modeNodeByte     = 0
	modeHeadlessByte = 1
)

// EncodeHello builds a HELLO or HELLO_ACK payload.
func EncodeHello(mode, name string, peerCount int) ([]byte, error) {
	modeB, err := modeByte(mode)
	if err != nil {
		return nil, err
	}
	if len(name) > MaxNameSize {
		return nil, fmt.Errorf("name exceeds %d bytes", MaxNameSize)
	}
	if !utf8.ValidString(name) {
		return nil, errors.New("name must be valid UTF-8")
	}
	count, err := peerCountToU16(peerCount)
	if err != nil {
		return nil, err
	}
	out := make([]byte, helloHeaderSize+len(name))
	out[0] = modeB
	out[1] = byte(len(name))
	binary.BigEndian.PutUint16(out[2:4], count)
	copy(out[helloHeaderSize:], name)
	return out, nil
}

// DecodeHello parses a HELLO or HELLO_ACK payload.
func DecodeHello(payload []byte) (mode, name string, peerCount int, err error) {
	if len(payload) < helloHeaderSize {
		return "", "", 0, fmt.Errorf("hello payload too short: %d bytes", len(payload))
	}
	nameLen := int(payload[1])
	if nameLen > MaxNameSize {
		return "", "", 0, fmt.Errorf("hello name exceeds %d bytes", MaxNameSize)
	}
	if len(payload) != helloHeaderSize+nameLen {
		return "", "", 0, fmt.Errorf("hello length %d does not match name %d", len(payload), nameLen)
	}
	mode, err = modeName(payload[0])
	if err != nil {
		return "", "", 0, err
	}
	name = string(payload[helloHeaderSize : helloHeaderSize+nameLen])
	if !utf8.ValidString(name) {
		return "", "", 0, errors.New("name is not valid UTF-8")
	}
	peerCount = int(binary.BigEndian.Uint16(payload[2:4]))
	return mode, name, peerCount, nil
}

func modeByte(mode string) (uint8, error) {
	switch mode {
	case ModeNode:
		return modeNodeByte, nil
	case ModeHeadless:
		return modeHeadlessByte, nil
	default:
		return 0, fmt.Errorf("unknown mode %q", mode)
	}
}

func modeName(modeByteValue uint8) (string, error) {
	switch modeByteValue {
	case modeNodeByte:
		return ModeNode, nil
	case modeHeadlessByte:
		return ModeHeadless, nil
	default:
		return "", fmt.Errorf("unknown mode byte %d", modeByteValue)
	}
}
