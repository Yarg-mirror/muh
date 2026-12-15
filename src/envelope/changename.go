package envelope

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// EncodeChangeName builds a CHANGENAME payload: the new node
// name as raw UTF-8 bytes, no length prefix.
func EncodeChangeName(name string) ([]byte, error) {
	if err := validateChangeName(name); err != nil {
		return nil, err
	}
	return []byte(name), nil
}

// DecodeChangeName parses a CHANGENAME payload.
func DecodeChangeName(payload []byte) (string, error) {
	name := string(payload)
	if err := validateChangeName(name); err != nil {
		return "", err
	}
	return name, nil
}

// EncodeChangeNameAck builds a CHANGENAME_ACK payload: the
// responder's own current name, same format as CHANGENAME.
func EncodeChangeNameAck(name string) ([]byte, error) {
	return EncodeChangeName(name)
}

// DecodeChangeNameAck parses a CHANGENAME_ACK payload.
func DecodeChangeNameAck(payload []byte) (string, error) {
	return DecodeChangeName(payload)
}

func validateChangeName(name string) error {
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
