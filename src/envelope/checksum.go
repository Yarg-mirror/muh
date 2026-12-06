package envelope

import (
	"crypto/sha256"
	"fmt"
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
