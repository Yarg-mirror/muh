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

// MaxObservedSize bounds the observed-endpoint suffix carried by
// HELLO_ACK and PONG payloads.
const MaxObservedSize = 48

// Node modes carried by HELLO payloads.
const (
	ModeNode     = "node"
	ModeHeadless = "headless"
)

// HELLO payload: [mode u8][name_len u8][peer_count u16][name bytes]
// plus clé publique 32 o optionnelle ; toute autre longueur est rejetée.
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
	return EncodeHelloObserved(mode, name, peerCount, pubKey, "")
}

// EncodeHelloObserved builds a HELLO payload with an observed-endpoint
// suffix after the public key. A non-empty observed requires a
// 32-byte pubKey and at most MaxObservedSize bytes.
func EncodeHelloObserved(
	mode, name string, peerCount int, pubKey []byte, observed string,
) ([]byte, error) {
	modeB, err := validateHelloFields(mode, name, pubKey)
	if err != nil {
		return nil, err
	}
	if err := validateObserved(observed, pubKey); err != nil {
		return nil, err
	}
	count, err := peerCountToU16(peerCount)
	if err != nil {
		return nil, err
	}
	return assembleHello(modeB, name, count, pubKey, observed), nil
}

func validateObserved(observed string, pubKey []byte) error {
	if len(observed) > MaxObservedSize {
		return fmt.Errorf("observed endpoint exceeds %d bytes", MaxObservedSize)
	}
	if observed != "" && pubKey == nil {
		return errors.New("observed endpoint requires a public key")
	}
	return nil
}

func assembleHello(modeB byte, name string, count uint16,
	pubKey []byte, observed string,
) []byte {
	out := make([]byte, helloHeaderSize+len(name)+len(pubKey)+len(observed))
	out[0] = modeB
	out[1] = byte(len(name))
	binary.BigEndian.PutUint16(out[2:4], count)
	copy(out[helloHeaderSize:], name)
	copy(out[helloHeaderSize+len(name):], pubKey)
	copy(out[helloHeaderSize+len(name)+len(pubKey):], observed)
	return out
}

// helloShortLen validates the name length and total payload length,
// returning the offset just past the name.
func helloShortLen(payload []byte) (int, error) {
	nameLen := int(payload[1])
	shortLen := helloHeaderSize + nameLen
	if nameLen > MaxNameSize {
		return 0, fmt.Errorf("hello name exceeds %d bytes", MaxNameSize)
	}
	invalid := shortLen > len(payload) ||
		(len(payload) > shortLen &&
			shortLen+ed25519.PublicKeySize > len(payload))
	if invalid {
		return 0, fmt.Errorf("hello length %d does not match name %d", len(payload), nameLen)
	}
	return shortLen, nil
}

// decodeHelloBody decodes mode, name, peer count, the optional
// announced public key and its observed-endpoint suffix.
func decodeHelloBody(payload []byte, shortLen int) (string, string, int, []byte, string, error) {
	mode, err := modeName(payload[0])
	if err != nil {
		return "", "", 0, nil, "", err
	}
	name := string(payload[helloHeaderSize:shortLen])
	if !utf8.ValidString(name) {
		return "", "", 0, nil, "", errors.New("name is not valid UTF-8")
	}
	peerCount := int(binary.BigEndian.Uint16(payload[2:4]))
	pubKey, observed := helloKeyAndObserved(payload, shortLen)
	return mode, name, peerCount, pubKey, observed, nil
}

func helloKeyAndObserved(payload []byte, shortLen int) ([]byte, string) {
	keyLen := shortLen + ed25519.PublicKeySize
	if len(payload) >= keyLen {
		pubKey := append([]byte(nil), payload[shortLen:keyLen]...)
		suffix := payload[keyLen:]
		observed := ""
		if len(suffix) > 0 && MaxObservedSize >= len(suffix) {
			observed = string(suffix)
		}
		return pubKey, observed
	}
	return nil, ""
}

// DecodeHello parses a HELLO or HELLO_ACK payload, returning the announced
// public key (nil for the legacy short form) and observed endpoint.
func DecodeHello(payload []byte) (mode, name string, peerCount int, pubKey []byte, observed string, err error) {
	if len(payload) >= helloHeaderSize {
		shortLen, err := helloShortLen(payload)
		if err != nil {
			return "", "", 0, nil, "", err
		}
		return decodeHelloBody(payload, shortLen)
	}
	return "", "", 0, nil, "", fmt.Errorf("hello payload too short: %d bytes", len(payload))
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
