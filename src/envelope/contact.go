package envelope

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"unicode/utf8"
)

// OfferNonceSize is the size of a contact-offer nonce in bytes.
const OfferNonceSize = 16

const (
	offerNonceOffset   = 0
	offerPubkeyOffset  = OfferNonceSize
	offerNameLenOffset = OfferNonceSize + ed25519.PublicKeySize
	offerHeaderSize    = offerNameLenOffset + 1
)

// EncodeContactOffer builds a CONTACT_OFFER payload: nonce, public key,
// then a one-byte name length followed by the announced node name.
func EncodeContactOffer(offerNonce, publicKey []byte, name string) ([]byte, error) {
	if err := validateOfferNonce(offerNonce); err != nil {
		return nil, err
	}
	if err := validateOfferPubkey(publicKey); err != nil {
		return nil, err
	}
	if err := validateOfferName(name); err != nil {
		return nil, err
	}
	payload := make([]byte, offerHeaderSize+len(name))
	copy(payload[offerNonceOffset:], offerNonce)
	copy(payload[offerPubkeyOffset:], publicKey)
	payload[offerNameLenOffset] = byte(len(name))
	copy(payload[offerHeaderSize:], name)
	return payload, nil
}

// DecodeContactOffer parses a CONTACT_OFFER payload into its nonce,
// announced public key, and announced name.
func DecodeContactOffer(payload []byte) (offerNonce, publicKey []byte, name string, err error) {
	if offerHeaderSize > len(payload) {
		return nil, nil, "", fmt.Errorf("contact offer payload length %d is invalid", len(payload))
	}
	nameLength := int(payload[offerNameLenOffset])
	if len(payload) != offerHeaderSize+nameLength || nameLength > MaxNameSize {
		return nil, nil, "", fmt.Errorf("contact offer payload length %d is invalid", len(payload))
	}
	name = string(payload[offerHeaderSize:])
	if !utf8.ValidString(name) {
		return nil, nil, "", errors.New("contact offer name is not valid UTF-8")
	}
	offerNonce = append([]byte(nil), payload[:offerPubkeyOffset]...)
	publicKey = append([]byte(nil), payload[offerPubkeyOffset:offerNameLenOffset]...)
	return offerNonce, publicKey, name, nil
}

// EncodeContactOfferAck builds a CONTACT_OFFER_ACK payload: the echoed
// offer nonce followed by the acceptor public key.
func EncodeContactOfferAck(offerNonce, publicKey []byte) ([]byte, error) {
	if err := validateOfferNonce(offerNonce); err != nil {
		return nil, err
	}
	if err := validateOfferPubkey(publicKey); err != nil {
		return nil, err
	}
	payload := make([]byte, offerNameLenOffset)
	copy(payload[offerNonceOffset:], offerNonce)
	copy(payload[offerPubkeyOffset:], publicKey)
	return payload, nil
}

// DecodeContactOfferAck parses a CONTACT_OFFER_ACK payload into its
// echoed nonce and announced public key.
func DecodeContactOfferAck(payload []byte) (offerNonce, publicKey []byte, err error) {
	if len(payload) == offerNameLenOffset {
		offerNonce = append([]byte(nil), payload[:offerPubkeyOffset]...)
		publicKey = append([]byte(nil), payload[offerPubkeyOffset:]...)
		return offerNonce, publicKey, nil
	}
	return nil, nil, fmt.Errorf("contact offer ack payload must be %d bytes, got %d",
		offerNameLenOffset, len(payload))
}

func validateOfferNonce(offerNonce []byte) error {
	if len(offerNonce) != OfferNonceSize {
		return fmt.Errorf("offer nonce must be %d bytes, got %d", OfferNonceSize, len(offerNonce))
	}
	return nil
}

func validateOfferPubkey(publicKey []byte) error {
	if len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("public key must be %d bytes, got %d", ed25519.PublicKeySize, len(publicKey))
	}
	return nil
}

func validateOfferName(name string) error {
	if len(name) > MaxNameSize {
		return fmt.Errorf("name exceeds %d bytes", MaxNameSize)
	}
	if !utf8.ValidString(name) {
		return errors.New("name must be valid UTF-8")
	}
	return nil
}
