package envelope

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

const (
	BinaryMagic      = "UCHT"
	BinaryVersion    = 1
	BinaryMaxSize    = 1252 // Stability: fits IPv6 MTU 1300 (1252 + 40 + 8)
	BinaryHeaderSize = 102  // Stability: fixed in v1; v2 may extend
	BinaryMaxPayload = BinaryMaxSize - BinaryHeaderSize
)

// Header field offsets within the fixed 102-byte header.
const (
	offMagic       = 0
	offVersion     = 4
	offType        = 5
	offFlags       = 6
	offReserved    = 7
	offSenderID    = 8
	offRecipientID = 24
	offTimestamp   = 40
	offSeq         = 48
	offNonce       = 56
	offPayloadLen  = 68
	offChecksum    = 70
)

// signatureSize est la taille du trailer Ed25519 présent quand FlagsSigned
// est positionné : jamais compté dans payload_len du header.
const signatureSize = 64

// Signature is an Ed25519 signature trailer in raw bytes.
type Signature [signatureSize]byte

func validEnvelopeType(typ EnvelopeType) bool {
	return typ >= HELLO && typ <= SEARCH_PEER_ACK
}

// Checksum is a SHA-256 digest in raw bytes. The zero value means
// "not computed yet"; MarshalBinary always sets it.
type Checksum [sha256.Size]byte

// Hex returns the lowercase hex form of the checksum.
func (checksum Checksum) Hex() string {
	return hex.EncodeToString(checksum[:])
}

// String returns the hex form, for logs and formatting.
func (checksum Checksum) String() string {
	return checksum.Hex()
}

// ParseChecksumHex decodes a hex SHA-256 checksum into its raw bytes.
func ParseChecksumHex(text string) (Checksum, error) {
	var sum Checksum
	decoded, err := hex.DecodeString(text)
	if err != nil {
		return sum, fmt.Errorf("decode checksum: %w", err)
	}
	if len(decoded) != sha256.Size {
		return sum, fmt.Errorf("checksum must be %d bytes, got %d", sha256.Size, len(decoded))
	}
	copy(sum[:], decoded)
	return sum, nil
}

// Fingerprint returns the 16-byte identifier used for endpoints in v0 and
// public keys in v1.
func Fingerprint(value string) [16]byte {
	sum := sha256.Sum256([]byte(value))
	var fingerprint [16]byte
	copy(fingerprint[:], sum[:16])
	return fingerprint
}

func (e *Envelope) validateBinaryFields() error {
	if e.Flags&^FlagsSigned != 0 {
		return fmt.Errorf("unknown envelope flags %d", e.Flags)
	}
	if !validEnvelopeType(e.Type) {
		return fmt.Errorf("invalid envelope type %d for binary format", int(e.Type))
	}
	if len(e.Payload) > BinaryMaxPayload {
		return fmt.Errorf("payload exceeds binary max size %d", BinaryMaxPayload)
	}
	return nil
}

func (e *Envelope) binaryHeader(checksum Checksum) []byte {
	header := make([]byte, BinaryHeaderSize)
	copy(header[offMagic:offVersion], BinaryMagic)
	header[offVersion] = BinaryVersion
	header[offType] = byte(e.Type)
	header[offFlags] = e.Flags
	header[offReserved] = 0
	copy(header[offSenderID:offRecipientID], e.SenderID[:])
	copy(header[offRecipientID:offTimestamp], e.RecipientID[:])
	binary.BigEndian.PutUint64(header[offTimestamp:offSeq], uint64(e.Timestamp.UTC().UnixNano()))
	binary.BigEndian.PutUint64(header[offSeq:offNonce], e.Seq)
	copy(header[offNonce:offPayloadLen], e.Nonce[:])
	binary.BigEndian.PutUint16(header[offPayloadLen:offChecksum], uint16(len(e.Payload)))
	copy(header[offChecksum:BinaryHeaderSize], checksum[:])
	return header
}

func (e *Envelope) binaryChecksum() (Checksum, error) {
	if err := e.validateBinaryFields(); err != nil {
		return Checksum{}, err
	}
	header := e.binaryHeader(Checksum{})
	sum := sha256.Sum256(append(header, e.Payload...))
	return Checksum(sum), nil
}

// compareChecksums compares the stored checksum with the computed one.
func compareChecksums(stored, computed Checksum, typ EnvelopeType) error {
	if !bytes.Equal(stored[:], computed[:]) {
		return fmt.Errorf("binary checksum mismatch for envelope type %s",
			typ.String())
	}
	return nil
}

// ValidateBinary checks that the envelope checksum matches the binary layout.
func (e *Envelope) ValidateBinary() error {
	if e.Checksum == (Checksum{}) {
		return errors.New("envelope Checksum is empty")
	}
	computed, err := e.binaryChecksum()
	if err != nil {
		return err
	}
	return compareChecksums(e.Checksum, computed, e.Type)
}

// MarshalBinary encodes the envelope in the fixed binary UDP format.
// It sets e.Checksum to the computed digest (callers rely on it).
func (e *Envelope) MarshalBinary() ([]byte, error) {
	sum, err := e.binaryChecksum()
	if err != nil {
		return nil, err
	}
	e.Checksum = sum
	header := e.binaryHeader(sum)
	out := make([]byte, 0, len(header)+len(e.Payload))
	out = append(out, header...)
	out = append(out, e.Payload...)
	return out, nil
}

// UnmarshalBinary decodes a binary envelope. It rejects malformed headers and
// does not validate the checksum; call ValidateBinary for that.
func (e *Envelope) UnmarshalBinary(data []byte) error {
	if err := validateHeader(data); err != nil {
		return err
	}
	payloadLen := int(binary.BigEndian.Uint16(data[offPayloadLen:offChecksum]))
	if err := validatePayloadLength(data, payloadLen); err != nil {
		return err
	}
	e.parseHeaderFields(data)
	if data[offFlags]&FlagsSigned != 0 {
		payloadEnd := BinaryHeaderSize + payloadLen
		var signature Signature
		copy(signature[:], data[payloadEnd:payloadEnd+signatureSize])
		e.Signature = &signature
		e.Payload = append([]byte(nil), data[BinaryHeaderSize:payloadEnd]...)
	}
	return nil
}

func validateHeader(data []byte) error {
	if len(data) < BinaryHeaderSize {
		return fmt.Errorf("binary envelope too short: %d bytes", len(data))
	}
	if string(data[offMagic:offVersion]) != BinaryMagic {
		return fmt.Errorf("invalid binary magic %q", string(data[offMagic:offVersion]))
	}
	if data[offVersion] != BinaryVersion {
		return fmt.Errorf("unsupported binary version %d", data[offVersion])
	}
	return validateHeaderKind(data)
}

func validateHeaderKind(data []byte) error {
	if data[offReserved] != 0 {
		return fmt.Errorf("binary reserved byte must be zero")
	}
	if data[offFlags]&^FlagsSigned != 0 {
		return fmt.Errorf("unknown envelope flags %d", data[offFlags])
	}
	if typ := EnvelopeType(data[offType]); !validEnvelopeType(typ) {
		return fmt.Errorf("invalid binary envelope type %d", data[offType])
	}
	return nil
}

// validatePayloadLength checks payload bounds and length against data.
// Signed trailer bytes count in datagram length, not payload_len.
func validatePayloadLength(data []byte, payloadLen int) error {
	if payloadLen > BinaryMaxPayload {
		return fmt.Errorf("binary payload exceeds max size %d", BinaryMaxPayload)
	}
	want := BinaryHeaderSize + payloadLen
	if data[offFlags]&FlagsSigned != 0 {
		want += signatureSize
	}
	if want-BinaryMaxSize > 0 {
		return fmt.Errorf("binary envelope exceeds max size %d", BinaryMaxSize)
	}
	if len(data) != want {
		return fmt.Errorf("binary envelope length %d does not match payload %d",
			len(data), payloadLen)
	}
	return nil
}

// parseHeaderFields extracts all header fields into the envelope.
func (e *Envelope) parseHeaderFields(data []byte) {
	e.Type = EnvelopeType(data[offType])
	e.Flags = data[offFlags]
	copy(e.SenderID[:], data[offSenderID:offRecipientID])
	copy(e.RecipientID[:], data[offRecipientID:offTimestamp])
	e.Timestamp = time.Unix(0, int64(binary.BigEndian.Uint64(data[offTimestamp:offSeq]))).UTC()
	e.Seq = binary.BigEndian.Uint64(data[offSeq:offNonce])
	copy(e.Nonce[:], data[offNonce:offPayloadLen])
	copy(e.Checksum[:], data[offChecksum:BinaryHeaderSize])
	e.Payload = append([]byte(nil), data[BinaryHeaderSize:]...)
}
