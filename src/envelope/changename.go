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

// EncodeChangeNameAck builds an empty CHANGENAME_ACK payload.
func EncodeChangeNameAck() []byte {
	return []byte{}
}

// DecodeChangeNameAck parses a CHANGENAME_ACK payload: it must
// be empty.
func DecodeChangeNameAck(payload []byte) error {
	if len(payload) != 0 {
		return fmt.Errorf("change name ack payload must be empty, got %d bytes", len(payload))
	}
	return nil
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
