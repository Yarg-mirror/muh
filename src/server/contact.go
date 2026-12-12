package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/store"
)

// SetContactStore installs the contact persistence used by the mutual
// acceptation exchange. A nil store disables offers.
func (s *Server) SetContactStore(contacts ContactStore) {
	s.contacts = contacts
}

// ProposeContact sends a CONTACT_OFFER for a candidate or outgoing
// contact whose peer is currently connected. A nil force resend still
// honors the per-fingerprint resend interval on reconnect paths only;
// an explicit call always resends an outgoing offer.
func (s *Server) ProposeContact(contactID string) error {
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, found, err := s.lookupContact(contactID)
	if err != nil {
		return err
	}
	if !found {
		return ErrContactNotFound
	}
	remote, present := s.remoteByFingerprint(contactID)
	if !present {
		return ErrPeerNotFound
	}
	return s.sendOfferLocked(contact, remote, true)
}

// AcceptContact marks an incoming contact accepted and acknowledges the
// offer. The local state converges even when the peer is currently
// absent: the next resent offer then draws a fresh acknowledgement.
func (s *Server) AcceptContact(contactID string) error {
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, found, err := s.lookupContact(contactID)
	if err != nil {
		return err
	}
	if !found {
		return ErrContactNotFound
	}
	if contact.State != store.ContactStateIncoming {
		return ErrInvalidContactState
	}
	offerNonce, decodeErr := hex.DecodeString(contact.OfferNonce)
	contact.State = store.ContactStateAccepted
	contact.OfferNonce = ""
	updated, err := s.contacts.UpdateContact(contact)
	if err != nil {
		return err
	}
	s.publishContact(updated)
	if decodeErr == nil && len(offerNonce) == envelope.OfferNonceSize {
		if remote, present := s.remoteByFingerprint(contactID); present {
			return s.writeOfferAck(remote, offerNonce)
		}
	}
	return nil
}

// RefuseContact silently deletes an incoming contact. The refused nonce
// is remembered for this session so a replayed offer does not re-prompt.
func (s *Server) RefuseContact(contactID string) error {
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, found, err := s.lookupContact(contactID)
	if err != nil {
		return err
	}
	if !found {
		return ErrContactNotFound
	}
	if contact.State != store.ContactStateIncoming {
		return ErrInvalidContactState
	}
	s.rememberRefused(contact)
	if err := s.contacts.DeleteContact(contactID); err != nil {
		return err
	}
	s.publishContact(contact)
	return nil
}

// maybeProposeContact runs after a handshake completes: a candidate
// contact starts its offer, an outgoing one resends within budget.
func (s *Server) maybeProposeContact(remote *net.UDPAddr) {
	if s.contacts == nil || s.identity == nil {
		return
	}
	publicKey, found := s.learnedPubKey(remote)
	if !found {
		return
	}
	contactID := fingerprintHex(publicKey)
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, stored, err := s.contacts.GetContact(contactID)
	if err != nil {
		log.Error("contact lookup failed", "id", contactID, "error", err)
		return
	}
	if !stored {
		return
	}
	if contact.State == store.ContactStateCandidate || contact.State == store.ContactStateOutgoing {
		if err := s.sendOfferLocked(contact, remote, false); err != nil {
			log.Error("contact offer failed", "id", contactID, "error", err)
		}
	}
}

func (s *Server) sendOfferLocked(contact store.Contact, remote *net.UDPAddr, force bool) error {
	switch contact.State {
	case store.ContactStateCandidate:
		return s.startOfferLocked(contact, remote)
	case store.ContactStateOutgoing:
		if s.claimOfferResend(contact.ID, force) {
			return s.resendOfferLocked(contact, remote)
		}
		return nil
	default:
		return ErrInvalidContactState
	}
}

func (s *Server) startOfferLocked(contact store.Contact, remote *net.UDPAddr) error {
	offerNonce, err := randomOfferNonce()
	if err != nil {
		return err
	}
	contact.State = store.ContactStateOutgoing
	contact.OfferNonce = hex.EncodeToString(offerNonce[:])
	if _, err := s.contacts.UpdateContact(contact); err != nil {
		return err
	}
	if err := s.writeOffer(remote, offerNonce[:]); err != nil {
		return err
	}
	s.markOfferSent(contact.ID)
	return nil
}

func (s *Server) resendOfferLocked(contact store.Contact, remote *net.UDPAddr) error {
	offerNonce, err := hex.DecodeString(contact.OfferNonce)
	if err != nil || len(offerNonce) != envelope.OfferNonceSize {
		return s.startOfferLocked(contact, remote)
	}
	if err := s.writeOffer(remote, offerNonce); err != nil {
		return err
	}
	s.markOfferSent(contact.ID)
	return nil
}

func (s *Server) writeOffer(remote *net.UDPAddr, offerNonce []byte) error {
	if s.identity == nil {
		return ErrIdentityUnavailable
	}
	payload, err := envelope.EncodeContactOffer(offerNonce, s.identity.PublicKey(), s.name)
	if err != nil {
		return fmt.Errorf("encode CONTACT_OFFER: %w", err)
	}
	return s.sendPayload(remote, envelope.CONTACT_OFFER, payload)
}

func (s *Server) writeOfferAck(remote *net.UDPAddr, offerNonce []byte) error {
	if s.identity == nil {
		return ErrIdentityUnavailable
	}
	payload, err := envelope.EncodeContactOfferAck(offerNonce, s.identity.PublicKey())
	if err != nil {
		return fmt.Errorf("encode CONTACT_OFFER_ACK: %w", err)
	}
	return s.sendPayload(remote, envelope.CONTACT_OFFER_ACK, payload)
}

func (s *Server) writeOfferAckLogged(remote *net.UDPAddr, offerNonce []byte) {
	if err := s.writeOfferAck(remote, offerNonce); err != nil {
		log.Error("contact offer ack failed", "remote", remote.String(), "error", err)
	}
}

func (s *Server) handleContactOffer(remote *net.UDPAddr, env *envelope.Envelope) {
	offerNonce, publicKey, announcedName, err := envelope.DecodeContactOffer(env.Payload)
	if err != nil {
		log.Warn("invalid CONTACT_OFFER payload", "remote", remote.String(), "error", err)
		return
	}
	learnedKey, found := s.learnedPubKey(remote)
	if !found || !bytes.Equal(publicKey, []byte(learnedKey)) {
		log.Debug("CONTACT_OFFER key mismatch", "remote", remote.String())
		return
	}
	if s.contacts == nil {
		return
	}
	contactID := fingerprintHex(ed25519.PublicKey(publicKey))
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	if s.refusedOffer(contactID, offerNonce) {
		return
	}
	contact, stored, getErr := s.contacts.GetContact(contactID)
	if getErr != nil {
		log.Error("contact lookup failed", "id", contactID, "error", getErr)
		return
	}
	s.handleOfferForContact(remote, contactID, contact, stored, offerNonce, publicKey, announcedName)
}

func (s *Server) handleOfferForContact(remote *net.UDPAddr, contactID string, contact store.Contact, stored bool, offerNonce, publicKey []byte, announcedName string) {
	switch {
	case !stored:
		s.insertIncomingContact(contactID, publicKey, announcedName, offerNonce)
	case contact.State == store.ContactStateAccepted:
		s.writeOfferAckLogged(remote, offerNonce)
	case contact.State == store.ContactStateOutgoing:
		s.acceptCrossedOffer(remote, contact, offerNonce)
	case contact.State == store.ContactStateIncoming:
		s.refreshIncomingOffer(contact, announcedName, offerNonce)
	case contact.State == store.ContactStateCandidate:
		s.markCandidateIncoming(contact, publicKey, announcedName, offerNonce)
	default:
		log.Warn("CONTACT_OFFER for contact in unknown state", "id", contactID, "state", contact.State)
	}
}

func (s *Server) handleContactOfferAck(remote *net.UDPAddr, env *envelope.Envelope) {
	offerNonce, publicKey, err := envelope.DecodeContactOfferAck(env.Payload)
	if err != nil {
		log.Warn("invalid CONTACT_OFFER_ACK payload", "remote", remote.String(), "error", err)
		return
	}
	learnedKey, found := s.learnedPubKey(remote)
	if !found || !bytes.Equal(publicKey, []byte(learnedKey)) {
		log.Debug("CONTACT_OFFER_ACK key mismatch", "remote", remote.String())
		return
	}
	if s.contacts == nil {
		return
	}
	contactID := fingerprintHex(ed25519.PublicKey(publicKey))
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, stored, getErr := s.contacts.GetContact(contactID)
	if getErr != nil {
		log.Error("contact lookup failed", "id", contactID, "error", getErr)
		return
	}
	if !stored || contact.State != store.ContactStateOutgoing {
		return
	}
	if hex.EncodeToString(offerNonce) != contact.OfferNonce {
		log.Debug("CONTACT_OFFER_ACK nonce mismatch", "id", contactID)
		return
	}
	contact.State = store.ContactStateAccepted
	contact.OfferNonce = ""
	s.updateAndPublishContact(contact)
}

func (s *Server) insertIncomingContact(contactID string, publicKey []byte, announcedName string, offerNonce []byte) {
	incoming := store.Contact{
		ID:         contactID,
		Name:       announcedName,
		Pubkey:     base64.StdEncoding.EncodeToString(publicKey),
		LastSeen:   contactTimestamp(),
		State:      store.ContactStateIncoming,
		OfferNonce: hex.EncodeToString(offerNonce),
	}
	stored, err := s.contacts.UpsertContact(incoming)
	if err != nil {
		log.Error("store incoming contact failed", "id", contactID, "error", err)
		return
	}
	s.publishContact(stored)
}

func (s *Server) acceptCrossedOffer(remote *net.UDPAddr, contact store.Contact, offerNonce []byte) {
	contact.State = store.ContactStateAccepted
	contact.OfferNonce = ""
	if _, updated := s.updateAndPublishContact(contact); updated {
		s.writeOfferAckLogged(remote, offerNonce)
	}
}

func (s *Server) refreshIncomingOffer(contact store.Contact, announcedName string, offerNonce []byte) {
	if hex.EncodeToString(offerNonce) == contact.OfferNonce {
		return
	}
	contact.OfferNonce = hex.EncodeToString(offerNonce)
	if announcedName != "" {
		contact.Name = announcedName
	}
	contact.LastSeen = contactTimestamp()
	s.updateAndPublishContact(contact)
}

func (s *Server) markCandidateIncoming(contact store.Contact, publicKey []byte, announcedName string, offerNonce []byte) {
	contact.State = store.ContactStateIncoming
	contact.OfferNonce = hex.EncodeToString(offerNonce)
	contact.Pubkey = base64.StdEncoding.EncodeToString(publicKey)
	contact.LastSeen = contactTimestamp()
	if contact.Name == "" {
		contact.Name = announcedName
	}
	s.updateAndPublishContact(contact)
}

func (s *Server) updateAndPublishContact(contact store.Contact) (store.Contact, bool) {
	updated, err := s.contacts.UpdateContact(contact)
	if err != nil {
		log.Error("contact update failed", "id", contact.ID, "error", err)
		return store.Contact{}, false
	}
	s.publishContact(updated)
	return updated, true
}

func (s *Server) publishContact(contact store.Contact) {
	s.publish(EventContact, contact)
}

func (s *Server) lookupContact(contactID string) (store.Contact, bool, error) {
	if s.contacts == nil {
		return store.Contact{}, false, ErrContactStoreUnavailable
	}
	return s.contacts.GetContact(contactID)
}

func (s *Server) remoteByFingerprint(contactID string) (*net.UDPAddr, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, knownPeer := range s.peers {
		if !knownPeer.hasPubKey {
			continue
		}
		peerKey := ed25519.PublicKey(knownPeer.pubKey[:])
		if fingerprintHex(peerKey) == contactID {
			return knownPeer.addr, true
		}
	}
	return nil, false
}

func fingerprintHex(publicKey ed25519.PublicKey) string {
	fingerprint := identity.Fingerprint(publicKey)
	return hex.EncodeToString(fingerprint[:])
}

func (s *Server) claimOfferResend(contactID string, force bool) bool {
	if force {
		return true
	}
	if s.offerSentAt == nil {
		s.offerSentAt = make(map[string]time.Time)
	}
	lastSentAt, seen := s.offerSentAt[contactID]
	if !seen {
		return true
	}
	return time.Since(lastSentAt) >= contactOfferResendInterval
}

func (s *Server) markOfferSent(contactID string) {
	if s.offerSentAt == nil {
		s.offerSentAt = make(map[string]time.Time)
	}
	s.offerSentAt[contactID] = time.Now()
}

func (s *Server) refusedOffer(contactID string, offerNonce []byte) bool {
	if s.refusedOffers == nil {
		return false
	}
	_, refused := s.refusedOffers[contactID+":"+hex.EncodeToString(offerNonce)]
	return refused
}

func (s *Server) rememberRefused(contact store.Contact) {
	if contact.OfferNonce == "" {
		return
	}
	if s.refusedOffers == nil {
		s.refusedOffers = make(map[string]struct{})
	}
	s.refusedOffers[contact.ID+":"+contact.OfferNonce] = struct{}{}
}

func randomOfferNonce() ([envelope.OfferNonceSize]byte, error) {
	var offerNonce [envelope.OfferNonceSize]byte
	if _, err := rand.Read(offerNonce[:]); err != nil {
		return offerNonce, fmt.Errorf("generate offer nonce: %w", err)
	}
	return offerNonce, nil
}

func contactTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339)
}
