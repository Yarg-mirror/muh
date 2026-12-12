package envelope

import (
	"crypto/ed25519"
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

// HELLO payload: [mode u8][name_len u8][peer_count u16][name bytes]
// [pubkey 32o optionnel].
// La clé publique est absente (payload court historique) ou présente en
// totalité après le nom ; toute autre longueur est rejetée.
const helloHeaderSize = 4

const (
	modeNodeByte     = 0
	modeHeadlessByte = 1
)

// validateHelloFields checks mode, name, and public key before encoding.
func validateHelloFields(mode, name string, pubKey []byte) (byte, error) {
	modeB, err := modeByte(mode)
	if err != nil {
		return 0, err
	}
	if len(name) > MaxNameSize {
		return 0, fmt.Errorf("name exceeds %d bytes", MaxNameSize)
	}
	if !utf8.ValidString(name) {
		return 0, errors.New("name must be valid UTF-8")
	}
	if pubKey != nil && len(pubKey) != ed25519.PublicKeySize {
		return 0, fmt.Errorf("public key must be %d bytes, got %d", ed25519.PublicKeySize, len(pubKey))
	}
	return modeB, nil
}

// EncodeHello builds a HELLO or HELLO_ACK payload. pubKey nil encodes the
// legacy short form; a 32-byte Ed25519 public key is appended after name.
func EncodeHello(mode, name string, peerCount int, pubKey []byte) ([]byte, error) {
	modeB, err := validateHelloFields(mode, name, pubKey)
	if err != nil {
		return nil, err
	}
	count, err := peerCountToU16(peerCount)
	if err != nil {
		return nil, err
	}
	out := make([]byte, helloHeaderSize+len(name)+len(pubKey))
	out[0] = modeB
	out[1] = byte(len(name))
	binary.BigEndian.PutUint16(out[2:4], count)
	copy(out[helloHeaderSize:], name)
	copy(out[helloHeaderSize+len(name):], pubKey)
	return out, nil
}

// helloShortLen validates the name length and total payload length,
// returning the offset just past the name.
func helloShortLen(payload []byte) (int, error) {
	nameLen := int(payload[1])
	shortLen := helloHeaderSize + nameLen
	if nameLen > MaxNameSize {
		return 0, fmt.Errorf("hello name exceeds %d bytes", MaxNameSize)
	}
	if len(payload) != shortLen && len(payload) != shortLen+ed25519.PublicKeySize {
		return 0, fmt.Errorf("hello length %d does not match name %d", len(payload), nameLen)
	}
	return shortLen, nil
}

// decodeHelloBody decodes mode, name, peer count, and the optional
// announced public key from a length-validated payload.
func decodeHelloBody(payload []byte, shortLen int) (string, string, int, []byte, error) {
	mode, err := modeName(payload[0])
	if err != nil {
		return "", "", 0, nil, err
	}
	name := string(payload[helloHeaderSize:shortLen])
	if !utf8.ValidString(name) {
		return "", "", 0, nil, errors.New("name is not valid UTF-8")
	}
	peerCount := int(binary.BigEndian.Uint16(payload[2:4]))
	var pubKey []byte
	if len(payload) == shortLen+ed25519.PublicKeySize {
		pubKey = append([]byte(nil), payload[shortLen:]...)
	}
	return mode, name, peerCount, pubKey, nil
}

// DecodeHello parses a HELLO or HELLO_ACK payload, returning the announced
// public key (nil for the legacy short form).
func DecodeHello(payload []byte) (mode, name string, peerCount int, pubKey []byte, err error) {
	if len(payload) >= helloHeaderSize {
		shortLen, err := helloShortLen(payload)
		if err != nil {
			return "", "", 0, nil, err
		}
		return decodeHelloBody(payload, shortLen)
	}
	return "", "", 0, nil, fmt.Errorf("hello payload too short: %d bytes", len(payload))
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
