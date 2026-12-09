// Package server implements the UDP chat node: handshake, peers, liveness,
// messaging and endpoint discovery.
package server

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// ValidateName checks the local or advertised node name.
func ValidateName(name string) error {
	if name == "" {
		return errors.New("name cannot be empty")
	}
	if len(name) > MaxNameSize {
		return fmt.Errorf("name exceeds %d bytes", MaxNameSize)
	}
	if !utf8.ValidString(name) {
		return errors.New("name must be valid UTF-8")
	}
	return nil
}
