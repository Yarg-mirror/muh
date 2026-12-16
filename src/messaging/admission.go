package messaging

import (
	"encoding/base64"
	"encoding/hex"
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

// limboMaxPerSender caps quarantined messages kept per sender key.
const limboMaxPerSender = 3

// senderIdentity resolves the authenticated fingerprints of a MSG. The
// mesh learned the signing key at handshake; header IDs are informational
// and only used when no key is learned (identity-less test harness).
func (s *Service) senderIdentity(remote *net.UDPAddr, env *envelope.Envelope) (string, string, bool) {
	senderID := ""
	if snapshot, known := s.mesh.PeerSnapshotByAddr(remote); known && snapshot.UserID != "" {
		senderID = snapshot.UserID
	} else if publicKey, learned := s.mesh.PubKeyByAddr(remote); learned {
		senderID = mesh.FingerprintHex(publicKey)
	} else if !identity.Fingerprint(env.SenderID).IsZero() {
		senderID = hex.EncodeToString(env.SenderID[:])
	}
	if senderID == "" {
		log.Warn("MSG without sender identity", "remote", remote.String())
		return "", "", false
	}
	return senderID, s.ownFingerprint(), true
}

// admitIncomingSender applies the admission policy: accepted contacts are
// readable, every other state is quarantined within the per-sender cap,
// and an over-cap message is dropped without acknowledgement.
func (s *Service) admitIncomingSender(remote *net.UDPAddr, env *envelope.Envelope) (limbo, admitted bool, senderID, recipientID string) {
	senderID, recipientID, resolved := s.senderIdentity(remote, env)
	if !resolved {
		return false, false, "", ""
	}
	if !s.hasContacts() {
		return false, true, senderID, recipientID
	}
	limbo, admitted = s.contactAdmission(remote, senderID)
	return limbo, admitted, senderID, recipientID
}

// contactAdmission checks the sender state and delegates the cap check.
func (s *Service) contactAdmission(remote *net.UDPAddr, senderID string) (limbo, admitted bool) {
	contact, found, err := s.contacts.GetContact(senderID)
	if err != nil {
		log.Error("contact lookup failed", "id", senderID, "error", err)
		return false, false
	}
	if found && contact.State == store.ContactStateAccepted {
		return false, true
	}
	if !found {
		s.insertIncomingFromMessage(remote, senderID)
	}
	return s.limboAdmission(senderID)
}

// limboAdmission stores within the per-sender cap, or drops over it.
func (s *Service) limboAdmission(senderID string) (limbo, admitted bool) {
	count, err := s.store.CountLimbo(senderID)
	if err != nil {
		log.Error("count limbo messages failed", "id", senderID, "error", err)
		return false, false
	}
	if count >= limboMaxPerSender {
		log.Warn("limbo cap reached, message dropped", "id", senderID,
			"cap", limboMaxPerSender)
		return true, false
	}
	return true, true
}

// insertIncomingFromMessage creates the incoming contact row for a first
// message from a stranger whose key the mesh already learned.
func (s *Service) insertIncomingFromMessage(remote *net.UDPAddr, senderID string) {
	publicKey, learned := s.mesh.PubKeyByAddr(remote)
	if !learned {
		return
	}
	contact := store.Contact{
		ID:       senderID,
		Pubkey:   base64.StdEncoding.EncodeToString(publicKey),
		LastSeen: contactTimestamp(),
		State:    store.ContactStateIncoming,
	}
	s.contactMu.Lock()
	stored, err := s.contacts.UpsertContact(contact)
	s.contactMu.Unlock()
	if err != nil {
		log.Error("store incoming contact failed", "id", senderID, "error", err)
		return
	}
	s.publishContact(stored)
}
