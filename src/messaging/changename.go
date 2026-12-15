package messaging

import (
	"encoding/hex"
	"fmt"
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/store"
)

// handleChangeName applies a rename notification from an
// accepted contact and answers best-effort with our own name.
func (s *Service) handleChangeName(remote *net.UDPAddr, env *envelope.Envelope) {
	name, err := envelope.DecodeChangeName(env.Payload)
	if err != nil {
		log.Warn("invalid change name payload",
			"remote", remote.String(), "error", err)
		return
	}
	fingerprint := s.authenticatedSenderFingerprint(remote, env)
	if fingerprint == "" {
		return
	}
	if !s.updateAcceptedContactName(fingerprint, name) {
		return
	}
	s.sendChangeNameAck(remote, fingerprint)
}

// handleChangeNameAck applies the responder name carried by an
// acknowledgement from an accepted contact.
func (s *Service) handleChangeNameAck(remote *net.UDPAddr, env *envelope.Envelope) {
	name, err := envelope.DecodeChangeNameAck(env.Payload)
	if err != nil {
		log.Warn("invalid change name ack payload",
			"remote", remote.String(), "error", err)
		return
	}
	fingerprint := s.authenticatedSenderFingerprint(remote, env)
	if fingerprint == "" {
		return
	}
	s.updateAcceptedContactName(fingerprint, name)
}

// authenticatedSenderFingerprint binds the header SenderID to
// the mesh-learned fingerprint for the remote address, so a
// signed envelope cannot attribute a rename to another contact.
func (s *Service) authenticatedSenderFingerprint(remote *net.UDPAddr, env *envelope.Envelope) string {
	sender := hex.EncodeToString(env.SenderID[:])
	for _, peer := range s.mesh.PeerInfos() {
		if peer.Address == remote.String() && peer.ID == sender {
			return sender
		}
	}
	return ""
}

func (s *Service) sendChangeNameAck(remote *net.UDPAddr, recipientFingerprint string) {
	payload, err := envelope.EncodeChangeNameAck(s.mesh.Name())
	if err != nil {
		log.Warn("encode change name ack failed", "error", err)
		return
	}
	err = s.sendNameEnvelope(remote, envelope.CHANGENAME_ACK, payload, recipientFingerprint)
	if err != nil {
		log.Warn("send change name ack failed",
			"remote", remote.String(), "error", err)
	}
}

// sendNameEnvelope signs a CHANGENAME-family envelope with our
// identity fingerprint as SenderID, unlike SendPayload which
// stamps the recipient endpoint ID instead.
func (s *Service) sendNameEnvelope(remote *net.UDPAddr, typ envelope.EnvelopeType, payload []byte, recipientFingerprint string) error {
	publicKey := s.mesh.OwnPublicKey()
	if publicKey == nil {
		return ErrIdentityUnavailable
	}
	recipient, err := identity.ParseFingerprintHex(recipientFingerprint)
	if err != nil {
		return fmt.Errorf("parse recipient fingerprint: %w", err)
	}
	senderFingerprint, ok := ownFingerprintBytes(publicKey)
	if !ok {
		return ErrIdentityUnavailable
	}
	env := &envelope.Envelope{
		Type: typ, Payload: payload,
		SenderID:    senderFingerprint,
		RecipientID: recipient,
	}
	data, err := s.mesh.EncodeEnvelope(remote, env)
	if err != nil {
		return err
	}
	_, err = s.mesh.Conn.WriteToUDP(data, remote)
	return err
}

// loadAcceptedContact returns the stored contact only when it
// exists in accepted state.
func (s *Service) loadAcceptedContact(fingerprint string) (store.Contact, bool) {
	if s.contacts == nil || fingerprint == "" {
		return store.Contact{}, false
	}
	contact, found, err := s.contacts.GetContact(fingerprint)
	if err != nil {
		log.Error("load contact for change name failed",
			"id", fingerprint, "error", err)
		return store.Contact{}, false
	}
	if !found || contact.State != store.ContactStateAccepted {
		return store.Contact{}, false
	}
	return contact, true
}

// updateAcceptedContactName stores the announced name on an
// accepted contact. It reports whether the contact qualified.
func (s *Service) updateAcceptedContactName(fingerprint, name string) bool {
	if name == "" {
		return false
	}
	contact, ok := s.loadAcceptedContact(fingerprint)
	if !ok {
		return false
	}
	if contact.Name == name {
		return true
	}
	contact.Name = name
	if _, err := s.contacts.UpdateContact(contact); err != nil {
		log.Error("persist change name failed",
			"id", fingerprint, "error", err)
		return false
	}
	return true
}
