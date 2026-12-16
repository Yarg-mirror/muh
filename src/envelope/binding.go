package envelope

import (
	"bytes"
	"crypto/ed25519"
	"errors"
)

// UserBindingDomain est le domaine de signature pour USER_BINDING.
const UserBindingDomain = "uchat-user-binding-v1"

// UserBinding représente la preuve cryptographique d'association
// transport ↔ utilisateur.
type UserBinding struct {
	UserPub      ed25519.PublicKey // 32 octets
	TransportPub ed25519.PublicKey // 32 octets
	UserSig      []byte            // 64 octets
}

// errUserBinding est retournée pour un payload invalide.
var errUserBinding = errors.New("user binding payload invalide")

// UserBindingMessage construit le message signé :
// UserBindingDomain || userPub || transportPub.
func UserBindingMessage(userPub, transportPub []byte) []byte {
	msg := make([]byte, 0, len(UserBindingDomain)+len(userPub)+len(transportPub))
	msg = append(msg, UserBindingDomain...)
	msg = append(msg, userPub...)
	msg = append(msg, transportPub...)
	return msg
}

// EncodeUserBinding encode un UserBinding en payload binaire.
// payload = userPub (32) || transportPub (32) || userSig (64)
func EncodeUserBinding(binding UserBinding) ([]byte, error) {
	if len(binding.UserPub) != ed25519.PublicKeySize {
		return nil, errUserBinding
	}
	if len(binding.TransportPub) != ed25519.PublicKeySize {
		return nil, errUserBinding
	}
	if len(binding.UserSig) != ed25519.SignatureSize {
		return nil, errUserBinding
	}
	payload := make([]byte, 0, ed25519.PublicKeySize*2+ed25519.SignatureSize)
	payload = append(payload, binding.UserPub...)
	payload = append(payload, binding.TransportPub...)
	payload = append(payload, binding.UserSig...)
	return payload, nil
}

// DecodeUserBinding décode un payload en UserBinding.
// payload != 128 octets ⇒ erreur.
func DecodeUserBinding(payload []byte) (UserBinding, error) {
	if len(payload) != ed25519.PublicKeySize*2+ed25519.SignatureSize {
		return UserBinding{}, errUserBinding
	}
	binding := UserBinding{
		UserPub:      ed25519.PublicKey(bytes.Clone(payload[:ed25519.PublicKeySize])),
		TransportPub: ed25519.PublicKey(bytes.Clone(payload[ed25519.PublicKeySize : 2*ed25519.PublicKeySize])),
		UserSig:      bytes.Clone(payload[2*ed25519.PublicKeySize:]),
	}
	return binding, nil
}
