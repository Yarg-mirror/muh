package envelope

import (
	"bytes"
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"unicode/utf8"
)

// MaxNameSize is the maximum node-name size in bytes.
const MaxNameSize = 16

// MaxObservedSize bounds the observed-endpoint suffix carried by
// HELLO_ACK and PONG payloads.
const MaxObservedSize = 48

// MaxLanCandidates caps the LAN candidates carried in a HELLO suffix.
const MaxLanCandidates = 4

const (
	lanCandidateWireSize  = 6 // 4-byte IPv4 + 2-byte port
	lanCandidateSeparator = byte(0)
)

// NodeMode is the closed node mode carried by HELLO payloads.
// Unknown marks a mode not learned yet; it is never sent on wire.
type NodeMode uint8

const (
	NodeModeUnknown NodeMode = iota
	NodeModeNode
	NodeModeHeadless
)

// String returns the textual mode name, "" when unknown.
func (mode NodeMode) String() string {
	switch mode {
	case NodeModeNode:
		return "node"
	case NodeModeHeadless:
		return "headless"
	default:
		return ""
	}
}

// HELLO payload: [mode u8][name_len u8][peer_count u16][name bytes]
// [clé publique 32 o][suffixe observed optionnel] ; toute autre
// longueur est rejetée.
const helloHeaderSize = 4

const (
	modeNodeByte     = 0
	modeHeadlessByte = 1
)

// validateHelloFields checks mode, name, and public key before encoding.
func validateHelloFields(mode NodeMode, name string, pubKey []byte) (byte, error) {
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
	if len(pubKey) != ed25519.PublicKeySize {
		return 0, fmt.Errorf("public key must be %d bytes, got %d", ed25519.PublicKeySize, len(pubKey))
	}
	return modeB, nil
}

// EncodeHelloObserved builds a HELLO payload with an observed-endpoint
// suffix after the 32-byte public key. Optional LAN candidates ride
// the same suffix after a zero-byte separator (6 bytes each); the
// total suffix stays within MaxObservedSize so pre-LAN decoders
// still accept the payload and merely ignore the observed text.
func EncodeHelloObserved(
	mode NodeMode, name string, peerCount int, pubKey []byte, observed string,
	candidates ...[]netip.AddrPort,
) ([]byte, error) {
	modeB, count, suffix, err := helloEncodeParts(mode, name, peerCount,
		pubKey, observed, candidates)
	if err != nil {
		return nil, err
	}
	return assembleHello(modeB, name, count, pubKey, suffix), nil
}

func helloEncodeParts(mode NodeMode, name string, peerCount int,
	pubKey []byte, observed string,
	candidates [][]netip.AddrPort,
) (byte, uint16, string, error) {
	modeB, err := validateHelloFields(mode, name, pubKey)
	if err != nil {
		return 0, 0, "", err
	}
	if err := validateObserved(observed, pubKey); err != nil {
		return 0, 0, "", err
	}
	count, suffix, err := helloCountSuffix(peerCount, observed, candidates)
	if err != nil {
		return 0, 0, "", err
	}
	return modeB, count, suffix, nil
}

func helloCountSuffix(peerCount int, observed string,
	candidates [][]netip.AddrPort,
) (uint16, string, error) {
	count, err := peerCountToU16(peerCount)
	if err != nil {
		return 0, "", err
	}
	suffix, err := helloSuffix(observed, flattenLanCandidates(candidates))
	if err != nil {
		return 0, "", err
	}
	return count, suffix, nil
}

func flattenLanCandidates(groups [][]netip.AddrPort) []netip.AddrPort {
	var flat []netip.AddrPort
	for _, group := range groups {
		flat = append(flat, group...)
	}
	return flat
}

func helloSuffix(observed string, candidates []netip.AddrPort) (string, error) {
	if len(candidates) > MaxLanCandidates {
		return "", fmt.Errorf("too many LAN candidates: %d", len(candidates))
	}
	suffix := []byte(observed)
	for _, candidate := range candidates {
		encoded, err := encodeLanCandidate(candidate)
		if err != nil {
			return "", err
		}
		if len(suffix) == len(observed) {
			suffix = append(suffix, lanCandidateSeparator)
		}
		suffix = append(suffix, encoded...)
	}
	if len(suffix) > MaxObservedSize {
		return "", fmt.Errorf("hello suffix exceeds %d bytes", MaxObservedSize)
	}
	return string(suffix), nil
}

// FitLanCandidates truncates candidates from the end so the total
// HELLO suffix stays within MaxObservedSize for a given observed
// endpoint text.
func FitLanCandidates(observed string,
	candidates []netip.AddrPort,
) []netip.AddrPort {
	count := len(candidates)
	for count > 0 &&
		len(observed)+1+lanCandidateWireSize*count > MaxObservedSize {
		count--
	}
	return candidates[:count]
}

func encodeLanCandidate(candidate netip.AddrPort) ([]byte, error) {
	if !candidate.Addr().Is4() {
		return nil, fmt.Errorf("LAN candidate is not IPv4: %v", candidate)
	}
	if candidate.Port() == 0 {
		return nil, fmt.Errorf("LAN candidate has port zero: %v", candidate)
	}
	ip4 := candidate.Addr().As4()
	encoded := make([]byte, 0, lanCandidateWireSize)
	encoded = append(encoded, ip4[:]...)
	return binary.BigEndian.AppendUint16(encoded, candidate.Port()), nil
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
	if shortLen+ed25519.PublicKeySize > len(payload) {
		return 0, fmt.Errorf("hello length %d does not match name %d", len(payload), nameLen)
	}
	return shortLen, nil
}

// HelloBody is a decoded HELLO or HELLO_ACK payload.
type HelloBody struct {
	Mode       NodeMode
	Name       string
	PeerCount  int
	PubKey     []byte
	Observed   string
	Candidates []netip.AddrPort
}

// decodeHelloBody decodes mode, name, peer count, the announced
// public key and its observed-endpoint suffix.
func decodeHelloBody(payload []byte, shortLen int) (HelloBody, error) {
	mode, err := modeName(payload[0])
	if err != nil {
		return HelloBody{}, err
	}
	name := string(payload[helloHeaderSize:shortLen])
	if !utf8.ValidString(name) {
		return HelloBody{}, errors.New("name is not valid UTF-8")
	}
	body := HelloBody{
		Mode: mode, Name: name,
		PeerCount: int(binary.BigEndian.Uint16(payload[2:4])),
	}
	pubKey, observed, candidates, err := helloKeyAndObserved(payload, shortLen)
	if err != nil {
		return HelloBody{}, err
	}
	body.PubKey, body.Observed, body.Candidates = pubKey, observed, candidates
	return body, nil
}

func helloKeyAndObserved(payload []byte, shortLen int) ([]byte, string, []netip.AddrPort, error) {
	keyLen := shortLen + ed25519.PublicKeySize
	pubKey := append([]byte(nil), payload[shortLen:keyLen]...)
	suffix := payload[keyLen:]
	if len(suffix) > MaxObservedSize {
		return nil, "", nil, fmt.Errorf("observed endpoint exceeds %d bytes", MaxObservedSize)
	}
	observed, candidates := splitHelloSuffix(suffix)
	return pubKey, observed, candidates, nil
}

// splitHelloSuffix separates the observed endpoint text from the
// optional binary LAN candidates after the separator byte. A
// malformed candidate section is ignored, never fatal: identity
// is proven by the public key, not by the suffix.
func splitHelloSuffix(suffix []byte) (string, []netip.AddrPort) {
	index := bytes.IndexByte(suffix, lanCandidateSeparator)
	if index == -1 {
		return string(suffix), nil
	}
	observed := string(suffix[:index])
	return observed, decodeLanCandidateSection(suffix[index+1:])
}

func decodeLanCandidateSection(encoded []byte) []netip.AddrPort {
	if len(encoded) == 0 || len(encoded)%lanCandidateWireSize != 0 {
		return nil
	}
	candidates := make([]netip.AddrPort, 0, MaxLanCandidates)
	for len(encoded) >= lanCandidateWireSize {
		if len(candidates) == MaxLanCandidates {
			break
		}
		chunk := encoded[:lanCandidateWireSize]
		encoded = encoded[lanCandidateWireSize:]
		if candidate, ok := decodeLanCandidate(chunk); ok {
			candidates = append(candidates, candidate)
		}
	}
	return candidates
}

func decodeLanCandidate(chunk []byte) (netip.AddrPort, bool) {
	port := binary.BigEndian.Uint16(chunk[4:lanCandidateWireSize])
	if port == 0 {
		return netip.AddrPort{}, false
	}
	var ipBytes [4]byte
	copy(ipBytes[:], chunk[:4])
	return netip.AddrPortFrom(netip.AddrFrom4(ipBytes), port), true
}

// DecodeHello parses a HELLO or HELLO_ACK payload.
func DecodeHello(payload []byte) (HelloBody, error) {
	if !(len(payload) >= helloHeaderSize) {
		return HelloBody{}, fmt.Errorf("hello payload too short: %d bytes", len(payload))
	}
	shortLen, err := helloShortLen(payload)
	if err != nil {
		return HelloBody{}, err
	}
	return decodeHelloBody(payload, shortLen)
}

func modeByte(mode NodeMode) (uint8, error) {
	switch mode {
	case NodeModeNode:
		return modeNodeByte, nil
	case NodeModeHeadless:
		return modeHeadlessByte, nil
	default:
		return 0, fmt.Errorf("unknown mode %d", mode)
	}
}

func modeName(modeByteValue uint8) (NodeMode, error) {
	switch modeByteValue {
	case modeNodeByte:
		return NodeModeNode, nil
	case modeHeadlessByte:
		return NodeModeHeadless, nil
	default:
		return NodeModeUnknown, fmt.Errorf("unknown mode byte %d", modeByteValue)
	}
}
