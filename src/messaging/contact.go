package messaging

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"time"
	"unicode/utf8"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

// OfferContact sends a CONTACT_OFFER for a candidate or outgoing
// contact whose peer is currently connected. It runs when a contact
// is added by public key; an outgoing offer is always resent, while
// reconnect resends honor the per-fingerprint resend interval.
// Self-contacts and headless peers never receive an offer: their
// pending row is dropped silently (see settleUndeliverableOffer).
func (s *Service) OfferContact(contactID string) error {
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	if s.IsLocked() {
		return ErrUserLocked
	}
	contact, found, err := s.lookupContact(contactID)
	if err != nil {
		return err
	}
	if !found {
		return ErrContactNotFound
	}
	remote, present := s.mesh.RemoteByFingerprint(contactID)
	if settled, err := s.settleUndeliverableOffer(contact, remote, present); settled || err != nil {
		return err
	}
	return s.dispatchOffer(contact, remote, present)
}

func (s *Service) dispatchOffer(contact store.Contact, remote *net.UDPAddr, present bool) error {
	if !present {
		s.mesh.SearchFingerprint(contact.ID)
		return mesh.ErrPeerNotFound
	}
	return s.sendOfferLocked(contact, remote, true)
}

// AcceptContact marks an incoming contact accepted and acknowledges the
// offer. The local state converges even when the peer is currently
// absent: the next resent offer then draws a fresh acknowledgement.
func (s *Service) AcceptContact(contactID string) error {
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, err := s.incomingContact(contactID)
	if err != nil {
		return err
	}
	offerNonce, nonceOK := contactOfferNonce(contact)
	updated, err := s.acceptContactRow(contact)
	if err != nil {
		return err
	}
	s.revealLimbo(contactID)
	s.publishContact(updated)
	s.replayAcceptedContact(contactID)
	return s.ackAcceptedOffer(contactID, offerNonce, nonceOK)
}

// incomingContact returns the contact if it is waiting for a decision.
func (s *Service) incomingContact(contactID string) (store.Contact, error) {
	contact, found, err := s.lookupContact(contactID)
	if err != nil {
		return store.Contact{}, err
	}
	if !found {
		return store.Contact{}, ErrContactNotFound
	}
	if contact.State != store.ContactStateIncoming {
		return store.Contact{}, ErrInvalidContactState
	}
	return contact, nil
}

func (s *Service) acceptContactRow(contact store.Contact) (store.Contact, error) {
	contact.State = store.ContactStateAccepted
	contact.OfferNonce = ""
	return s.contacts.UpdateContact(contact)
}

func (s *Service) ackAcceptedOffer(contactID string, offerNonce OfferNonce, nonceOK bool) error {
	if !nonceOK {
		return nil
	}
	if remote, present := s.mesh.RemoteByFingerprint(contactID); present {
		return s.writeOfferAck(remote, offerNonce[:])
	}
	return nil
}

// RefuseContact marks an incoming contact refused: the row and its
// offer nonce persist so a replayed offer stays refused across
// restarts, while limbo messages are purged. A fresh offer with a
// new nonce re-prompts as incoming; UnblockContact deletes the row.
func (s *Service) RefuseContact(contactID string) error {
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, err := s.incomingContact(contactID)
	if err != nil {
		return err
	}
	s.rememberRefused(contact)
	if err := s.purgeRefusedMessages(contactID); err != nil {
		return err
	}
	contact.State = store.ContactStateRefused
	updated, err := s.contacts.UpdateContact(contact)
	if err != nil {
		return err
	}
	s.publishContact(updated)
	return nil
}

func (s *Service) purgeRefusedMessages(contactID string) error {
	if !s.hasStore() {
		return nil
	}
	return s.store.DeleteMessagesBySender(contactID)
}

// UnblockContact deletes a refused contact row and forgets its
// refused nonces, so the next offer from that peer starts fresh.
func (s *Service) UnblockContact(contactID string) error {
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, found, err := s.lookupContact(contactID)
	if err != nil {
		return err
	}
	if !found {
		return ErrContactNotFound
	}
	if contact.State != store.ContactStateRefused {
		return ErrInvalidContactState
	}
	s.forgetRefused(contactID)
	if err := s.contacts.DeleteContact(contactID); err != nil {
		return err
	}
	s.publishContact(contact)
	return nil
}

// handshakeContact returns the stored contact authenticated by the
// peer at remote, if any.
func (s *Service) handshakeContact(remote *net.UDPAddr) (store.Contact, bool) {
	contactID := s.peerFingerprint(remote)
	if contactID == "" {
		return store.Contact{}, false
	}
	contact, stored, err := s.contacts.GetContact(contactID)
	if err != nil {
		log.Error("contact lookup failed", "id", contactID, "error", err)
		return store.Contact{}, false
	}
	return contact, stored
}

// sendOfferLogged sends an automatic offer and logs failures.
func (s *Service) sendOfferLogged(contact store.Contact, remote *net.UDPAddr) {
	if err := s.sendOfferLocked(contact, remote, false); err != nil {
		log.Error("contact offer failed", "id", contact.ID, "error", err)
	}
}

// settleUndeliverableOffer silently drops the pending row when the
// contact is ourselves or a headless peer (mode learned at HELLO):
// neither can ever receive or answer an offer. Reports whether the
// offer is settled and must not be sent.
func (s *Service) settleUndeliverableOffer(contact store.Contact, remote *net.UDPAddr, present bool) (bool, error) {
	if contact.ID == s.ownFingerprint() {
		return true, s.dropPendingContact(contact)
	}
	mode := mesh.ModeUnknown
	if snapshot, found := s.mesh.PeerSnapshotByAddr(remote); found {
		mode = snapshot.Mode
	}
	if present && mode == mesh.ModeHeadless {
		return true, s.dropPendingContact(contact)
	}
	return false, nil
}

// pendingOfferState reports whether a contact is in an offer-pending state.

// dropPendingContact deletes a candidate/outgoing row and publishes
// the contact event; settled (accepted/incoming) rows stay untouched.
func (s *Service) dropPendingContact(contact store.Contact) error {
	if !pendingOfferState(contact.State) {
		return nil
	}
	if err := s.contacts.DeleteContact(contact.ID); err != nil {
		return err
	}
	s.publishContact(contact)
	return nil
}

// ownFingerprint returns our hex fingerprint (user identity when locked
// mode is active and unlocked, mesh transport otherwise), or "".
func (s *Service) ownFingerprint() string {
	if userFP := s.UserFingerprint(); userFP != "" {
		return userFP
	}
	return s.mesh.OwnFingerprint()
}

// maybeOfferContact runs after a handshake completes: a candidate
// contact starts its offer, an outgoing one resends within budget.
func (s *Service) maybeOfferContact(remote *net.UDPAddr) {
	if !s.hasContacts() || s.ownPublicKey() == nil {
		return
	}
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, stored := s.handshakeContact(remote)
	if !stored {
		return
	}
	if s.offerSettled(contact, remote) {
		return
	}
	if pendingOfferState(contact.State) {
		s.sendOfferLogged(contact, remote)
	}
}

// offerSettled tente de solder une offre indélivrable et retourne true
// si le contact ne doit plus être offert.
func (s *Service) offerSettled(contact store.Contact, remote *net.UDPAddr) bool {
	settled, err := s.settleUndeliverableOffer(contact, remote, true)
	if err != nil {
		log.Error("contact drop failed", "id", contact.ID, "error", err)
	}
	return settled || err != nil
}

func (s *Service) sendOfferLocked(contact store.Contact, remote *net.UDPAddr, force bool) error {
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

func (s *Service) startOfferLocked(contact store.Contact, remote *net.UDPAddr) error {
	offerNonce, err := randomOfferNonce()
	if err != nil {
		return err
	}
	contact.State = store.ContactStateOutgoing
	contact.OfferNonce = offerNonce.Hex()
	if _, err := s.contacts.UpdateContact(contact); err != nil {
		return err
	}
	if err := s.writeOffer(remote, offerNonce[:]); err != nil {
		return err
	}
	s.markOfferSent(contact.ID)
	return nil
}

func (s *Service) resendOfferLocked(contact store.Contact, remote *net.UDPAddr) error {
	storedNonce, ok := contactOfferNonce(contact)
	if !ok {
		return s.startOfferLocked(contact, remote)
	}
	if err := s.writeOffer(remote, storedNonce[:]); err != nil {
		return err
	}
	s.markOfferSent(contact.ID)
	return nil
}

// ownPublicKey returns the key that identifies this node in contact
// exchanges: the unlocked user public key when bound, else the mesh
// transport public key (headless/legacy).
func (s *Service) ownPublicKey() ed25519.PublicKey {
	if pub := s.ownUserPublicKey(); pub != nil {
		return pub
	}
	return s.mesh.OwnPublicKey()
}

func (s *Service) writeOffer(remote *net.UDPAddr, offerNonce []byte) error {
	publicKey := s.ownPublicKey()
	if publicKey == nil {
		return ErrIdentityUnavailable
	}
	payload, err := envelope.EncodeContactOffer(offerNonce, publicKey, s.mesh.Name())
	if err != nil {
		return fmt.Errorf("encode CONTACT_OFFER: %w", err)
	}
	return s.mesh.SendPayload(remote, envelope.CONTACT_OFFER, payload)
}

func (s *Service) writeOfferAck(remote *net.UDPAddr, offerNonce []byte) error {
	publicKey := s.ownPublicKey()
	if publicKey == nil {
		return ErrIdentityUnavailable
	}
	payload, err := envelope.EncodeContactOfferAck(offerNonce, publicKey)
	if err != nil {
		return fmt.Errorf("encode CONTACT_OFFER_ACK: %w", err)
	}
	return s.mesh.SendPayload(remote, envelope.CONTACT_OFFER_ACK, payload)
}

func (s *Service) writeOfferAckLogged(remote *net.UDPAddr, offerNonce []byte) {
	if err := s.writeOfferAck(remote, offerNonce); err != nil {
		log.Error("contact offer ack failed", "remote", remote.String(), "error", err)
	}
}

func (s *Service) handleContactOffer(remote *net.UDPAddr, env *envelope.Envelope) {
	offerNonce, publicKey, announcedName, err := envelope.DecodeContactOffer(env.Payload)
	if err != nil {
		log.Warn("invalid CONTACT_OFFER payload", "remote", remote.String(), "error", err)
		return
	}
	contactID, ok := s.authenticatedOfferContact(remote, publicKey, "CONTACT_OFFER")
	if !ok {
		return
	}
	s.routeContactOffer(remote, contactID, offerNonce, publicKey, announcedName)
}

func (s *Service) routeContactOffer(remote *net.UDPAddr, contactID string, offerNonce, publicKey []byte, announcedName string) {
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	if s.refusedOffer(contactID, offerNonce) {
		s.mesh.SendReject(remote, envelope.RejectContactRefused)
		return
	}
	contact, stored, getErr := s.contacts.GetContact(contactID)
	if getErr != nil {
		log.Error("contact lookup failed", "id", contactID, "error", getErr)
		return
	}
	s.handleOfferForContact(remote, contactID, contact, stored, offerNonce, publicKey, announcedName)
}

func (s *Service) handleOfferForContact(remote *net.UDPAddr, contactID string, contact store.Contact, stored bool, offerNonce, publicKey []byte, announcedName string) {
	switch {
	case !stored:
		s.insertIncomingContact(contactID, publicKey, announcedName, offerNonce)
	case contact.State == store.ContactStateRefused:
		s.handleRefusedOffer(remote, contact, offerNonce, announcedName)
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

func (s *Service) handleContactOfferAck(remote *net.UDPAddr, env *envelope.Envelope) {
	offerNonce, publicKey, err := envelope.DecodeContactOfferAck(env.Payload)
	if err != nil {
		log.Warn("invalid CONTACT_OFFER_ACK payload", "remote", remote.String(), "error", err)
		return
	}
	contactID, ok := s.authenticatedOfferContact(remote, publicKey, "CONTACT_OFFER_ACK")
	if !ok {
		return
	}
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, stored, getErr := s.contacts.GetContact(contactID)
	if getErr != nil {
		log.Error("contact lookup failed", "id", contactID, "error", getErr)
		return
	}
	s.acceptConfirmedOffer(contact, stored, offerNonce)
}

func (s *Service) authenticatedOfferContact(remote *net.UDPAddr, publicKey []byte, kind string) (string, bool) {
	if !s.authenticatedOfferKey(remote, publicKey, kind) {
		return "", false
	}
	if !s.hasContacts() {
		return "", false
	}
	return mesh.FingerprintHex(ed25519.PublicKey(publicKey)), true
}

// authenticatedOfferKey vérifie que publicKey est la clé authentifiée du pair :
// la clé utilisateur liée si le pair est bound, sinon la clé transport apprise.
func (s *Service) authenticatedOfferKey(remote *net.UDPAddr, publicKey []byte, kind string) bool {
	if len(publicKey) == ed25519.PublicKeySize {
		if snapshot, known := s.mesh.PeerSnapshotByAddr(remote); known &&
			snapshot.UserID != "" &&
			mesh.FingerprintHex(ed25519.PublicKey(publicKey)) == snapshot.UserID {
			return true
		}
	}
	learnedKey, found := s.mesh.PubKeyByAddr(remote)
	if !found || !bytes.Equal(publicKey, []byte(learnedKey)) {
		log.Debug(kind+" key mismatch", "remote", remote.String())
		return false
	}
	return true
}

// peerFingerprint returns the peer's user fingerprint when bound, else the
// transport fingerprint of its learned key.
func (s *Service) peerFingerprint(remote *net.UDPAddr) string {
	if snapshot, known := s.mesh.PeerSnapshotByAddr(remote); known && snapshot.UserID != "" {
		return snapshot.UserID
	}
	publicKey, found := s.mesh.PubKeyByAddr(remote)
	if !found {
		return ""
	}
	return mesh.FingerprintHex(publicKey)
}

func (s *Service) acceptConfirmedOffer(contact store.Contact, stored bool, offerNonce []byte) {
	if !stored || contact.State != store.ContactStateOutgoing {
		return
	}
	storedNonce, storedOK := contactOfferNonce(contact)
	offeredNonce, offeredOK := offerNonceFromBytes(offerNonce)
	if !storedOK || !offeredOK || storedNonce != offeredNonce {
		log.Debug("CONTACT_OFFER_ACK nonce mismatch", "id", contact.ID)
		return
	}
	contact.State = store.ContactStateAccepted
	contact.OfferNonce = ""
	s.updateAndPublishContact(contact)
	s.replayAcceptedContact(contact.ID)
}

func (s *Service) insertIncomingContact(contactID string, publicKey []byte, announcedName string, offerNonce []byte) {
	incoming := store.Contact{
		ID:         contactID,
		Name:       announcedName,
		Pubkey:     base64.StdEncoding.EncodeToString(publicKey),
		LastSeen:   contactTimestamp(),
		State:      store.ContactStateIncoming,
		OfferNonce: offerNonceHex(offerNonce),
	}
	stored, err := s.contacts.UpsertContact(incoming)
	if err != nil {
		log.Error("store incoming contact failed", "id", contactID, "error", err)
		return
	}
	s.publishContact(stored)
}

func (s *Service) acceptCrossedOffer(remote *net.UDPAddr, contact store.Contact, offerNonce []byte) {
	contact.State = store.ContactStateAccepted
	contact.OfferNonce = ""
	if _, updated := s.updateAndPublishContact(contact); updated {
		s.writeOfferAckLogged(remote, offerNonce)
	}
}

// handleRefusedOffer ignores a replay of the refused offer nonce
// and re-prompts as incoming when the peer offers again with a
// fresh nonce.
func (s *Service) handleRefusedOffer(remote *net.UDPAddr, contact store.Contact, offerNonce []byte, announcedName string) {
	storedNonce, storedOK := contactOfferNonce(contact)
	offeredNonce, offeredOK := offerNonceFromBytes(offerNonce)
	if storedOK && offeredOK && storedNonce == offeredNonce {
		s.mesh.SendReject(remote, envelope.RejectContactRefused)
		return
	}
	contact.State = store.ContactStateIncoming
	contact.OfferNonce = offerNonceHex(offerNonce)
	if announcedName != "" {
		contact.Name = announcedName
	}
	contact.LastSeen = contactTimestamp()
	s.updateAndPublishContact(contact)
}

func (s *Service) refreshIncomingOffer(contact store.Contact, announcedName string, offerNonce []byte) {
	storedNonce, storedOK := contactOfferNonce(contact)
	offeredNonce, offeredOK := offerNonceFromBytes(offerNonce)
	if storedOK && offeredOK && storedNonce == offeredNonce {
		return
	}
	contact.OfferNonce = offerNonceHex(offerNonce)
	if announcedName != "" {
		contact.Name = announcedName
	}
	contact.LastSeen = contactTimestamp()
	s.updateAndPublishContact(contact)
}

func (s *Service) markCandidateIncoming(contact store.Contact, publicKey []byte, announcedName string, offerNonce []byte) {
	contact.State = store.ContactStateIncoming
	contact.OfferNonce = offerNonceHex(offerNonce)
	contact.Pubkey = base64.StdEncoding.EncodeToString(publicKey)
	contact.LastSeen = contactTimestamp()
	if contact.Name == "" {
		contact.Name = announcedName
	}
	s.updateAndPublishContact(contact)
}

func (s *Service) updateAndPublishContact(contact store.Contact) (store.Contact, bool) {
	updated, err := s.contacts.UpdateContact(contact)
	if err != nil {
		log.Error("contact update failed", "id", contact.ID, "error", err)
		return store.Contact{}, false
	}
	if updated.State == store.ContactStateAccepted {
		s.revealLimbo(updated.ID)
	}
	s.publishContact(updated)
	return updated, true
}

// revealLimbo makes quarantined messages readable once the contact is
// accepted; a storage failure is logged and self-heals on the next
// acceptance path.
func (s *Service) revealLimbo(senderID string) {
	if !s.hasStore() {
		return
	}
	if err := s.store.RevealLimbo(senderID); err != nil {
		log.Error("reveal limbo messages failed", "id", senderID, "error", err)
	}
}

func (s *Service) publishContact(contact store.Contact) {
	s.mesh.Publish(mesh.EventContact, contact)
}

func (s *Service) lookupContact(contactID string) (store.Contact, bool, error) {
	if !s.hasContacts() {
		return store.Contact{}, false, ErrContactStoreUnavailable
	}
	return s.contacts.GetContact(contactID)
}

const maxNicknameSize = 32

// SetContactNickname stores the local display alias of a
// contact; an empty nickname clears it. The announced name
// keeps following CHANGENAME/HELLO underneath.
func (s *Service) SetContactNickname(contactID, nickname string) error {
	if len(nickname) > maxNicknameSize || !utf8.ValidString(nickname) {
		return ErrInvalidNickname
	}
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	contact, found, err := s.lookupContact(contactID)
	if err != nil {
		return err
	}
	if !found {
		return ErrContactNotFound
	}
	contact.Nickname = nickname
	_, err = s.contacts.UpdateContact(contact)
	return err
}

func (s *Service) claimOfferResend(contactID string, force bool) bool {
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

func (s *Service) markOfferSent(contactID string) {
	if s.offerSentAt == nil {
		s.offerSentAt = make(map[string]time.Time)
	}
	s.offerSentAt[contactID] = time.Now()
}

func randomOfferNonce() (OfferNonce, error) {
	var offerNonce OfferNonce
	if _, err := rand.Read(offerNonce[:]); err != nil {
		return offerNonce, fmt.Errorf("generate offer nonce: %w", err)
	}
	return offerNonce, nil
}

// contactOfferNonce decodes the stored hex nonce; ok is false when
// the nonce is absent or not a full wire nonce.

// offerNonceFromBytes converts a wire nonce part to OfferNonce.

// offerNonceHex returns the canonical stored hex form of a wire nonce.

func contactTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339)
}
