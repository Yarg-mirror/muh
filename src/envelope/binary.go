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

// Fingerprint returns the 16-byte identifier used for endpoints in v0 and
// public keys in v1.
func Fingerprint(value string) [16]byte {
	sum := sha256.Sum256([]byte(value))
	var id [16]byte
	copy(id[:], sum[:16])
	return id
}

func (e *Envelope) validateBinaryFields() error {
	if e.Type < HELLO || e.Type > ENDPOINT_REPLY {
		return fmt.Errorf("invalid envelope type %d for binary format", int(e.Type))
	}
	if len(e.Payload) > BinaryMaxPayload {
		return fmt.Errorf("payload exceeds binary max size %d", BinaryMaxPayload)
	}
	return nil
}

func peerCountToU16(peerCount int) (uint16, error) {
	if peerCount < 0 || peerCount > 65535 {
		return 0, fmt.Errorf("peer count %d out of uint16 range", peerCount)
	}
	return uint16(peerCount), nil
}

func (e *Envelope) binaryHeader(checksum [32]byte) []byte {
	header := make([]byte, BinaryHeaderSize)
	copy(header[0:4], BinaryMagic)
	header[4] = BinaryVersion
	header[5] = byte(e.Type)
	header[6] = e.Flags
	header[7] = 0
	copy(header[8:24], e.SenderID[:])
	copy(header[24:40], e.RecipientID[:])
	binary.BigEndian.PutUint64(header[40:48], uint64(e.Timestamp.UTC().UnixNano()))
	binary.BigEndian.PutUint64(header[48:56], e.Seq)
	copy(header[56:68], e.Nonce[:])
	binary.BigEndian.PutUint16(header[68:70], uint16(len(e.Payload)))
	copy(header[70:102], checksum[:])
	return header
}

func (e *Envelope) binaryChecksum() ([32]byte, error) {
	if err := e.validateBinaryFields(); err != nil {
		return [32]byte{}, err
	}
	var zero [32]byte
	header := e.binaryHeader(zero)
	sum := sha256.Sum256(append(header, e.Payload...))
	return sum, nil
}

// SetBinaryChecksum computes the SHA-256 digest over the binary header with
// the checksum field zeroed, followed by the payload.
func (e *Envelope) SetBinaryChecksum() error {
	sum, err := e.binaryChecksum()
	if err != nil {
		return err
	}
	e.Checksum = hex.EncodeToString(sum[:])
	return nil
}

// validateChecksumFormat checks that the checksum field is non-empty,
// has the correct length (64 hex chars), and is valid hex.
// Returns the decoded checksum bytes on success.
func validateChecksumFormat(checksum string) ([32]byte, error) {
	if checksum == "" {
		return [32]byte{}, errors.New("envelope Checksum is empty")
	}
	if len(checksum) != 64 {
		return [32]byte{}, errors.New("checksum length must be 64 hex characters (SHA-256)")
	}
	stored, err := hex.DecodeString(checksum)
	if err != nil {
		return [32]byte{}, fmt.Errorf("decode checksum: %w", err)
	}
	var sum [32]byte
	copy(sum[:], stored)
	return sum, nil
}

// compareChecksums compares the stored checksum with the computed one.
func compareChecksums(stored, computed [32]byte, typ EnvelopeType) error {
	if !bytes.Equal(stored[:], computed[:]) {
		return fmt.Errorf("binary checksum mismatch for envelope type %s",
			typ.String())
	}
	return nil
}

// ValidateBinary checks that the envelope checksum matches the binary layout.
func (e *Envelope) ValidateBinary() error {
	stored, err := validateChecksumFormat(e.Checksum)
	if err != nil {
		return err
	}
	computed, err := e.binaryChecksum()
	if err != nil {
		return err
	}
	return compareChecksums(stored, computed, e.Type)
}

// MarshalBinary encodes the envelope in the fixed binary UDP format.
func (e *Envelope) MarshalBinary() ([]byte, error) {
	if err := e.SetBinaryChecksum(); err != nil {
		return nil, err
	}
	checksum, err := hex.DecodeString(e.Checksum)
	if err != nil {
		return nil, fmt.Errorf("decode checksum: %w", err)
	}
	var sum [32]byte
	copy(sum[:], checksum)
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
	payloadLen := int(binary.BigEndian.Uint16(data[68:70]))
	if err := validatePayloadLength(data, payloadLen); err != nil {
		return err
	}
	return e.parseHeaderFields(data, payloadLen)
}

// validateHeader checks magic, version, reserved byte, and type.
func validateHeader(data []byte) error {
	if len(data) < BinaryHeaderSize {
		return fmt.Errorf("binary envelope too short: %d bytes", len(data))
	}
	if string(data[0:4]) != BinaryMagic {
		return fmt.Errorf("invalid binary magic %q", string(data[0:4]))
	}
	if data[4] != BinaryVersion {
		return fmt.Errorf("unsupported binary version %d", data[4])
	}
	if data[7] != 0 {
		return fmt.Errorf("binary reserved byte must be zero")
	}
	typ := EnvelopeType(data[5])
	if typ < HELLO || typ > ENDPOINT_REPLY {
		return fmt.Errorf("invalid binary envelope type %d", data[5])
	}
	return nil
}

// validatePayloadLength checks that payload length is within bounds and matches data.
func validatePayloadLength(data []byte, payloadLen int) error {
	if payloadLen > BinaryMaxPayload {
		return fmt.Errorf("binary payload exceeds max size %d", BinaryMaxPayload)
	}
	if len(data) != BinaryHeaderSize+payloadLen {
		return fmt.Errorf("binary envelope length %d does not match payload %d",
			len(data), payloadLen)
	}
	return nil
}

// parseHeaderFields extracts all header fields into the envelope.
func (e *Envelope) parseHeaderFields(data []byte, payloadLen int) error {
	e.Type = EnvelopeType(data[5])
	e.Flags = data[6]
	e.SenderID = [16]byte{}
	e.RecipientID = [16]byte{}
	e.Nonce = [12]byte{}
	copy(e.SenderID[:], data[8:24])
	copy(e.RecipientID[:], data[24:40])
	e.Timestamp = time.Unix(0, int64(binary.BigEndian.Uint64(data[40:48]))).UTC()
	e.Seq = binary.BigEndian.Uint64(data[48:56])
	copy(e.Nonce[:], data[56:68])
	e.Checksum = hex.EncodeToString(data[70:102])
	e.Payload = append([]byte(nil), data[BinaryHeaderSize:]...)
	e.Sender = ""
	e.Recipient = ""
	return nil
}
