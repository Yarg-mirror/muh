package messaging

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"time"
	"unicode/utf8"

	"github.com/Yarg-mirror/muh/src/log"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

// validateMessageContent checks that the message is non-empty, valid UTF-8,
// and within the maximum payload size.
func validateMessageContent(msg string) error {
	if msg == "" {
		return fmt.Errorf("message must not be empty")
	}
	if !utf8.ValidString(msg) {
		return fmt.Errorf("message must be valid UTF-8")
	}
	if len(msg) > envelope.BinaryMaxPayload {
		return fmt.Errorf("message exceeds max payload size %d",
			envelope.BinaryMaxPayload)
	}
	return nil
}

// buildMessageEnvelope creates a MSG envelope for the given parameters.
func (s *Service) buildMessageEnvelope(recipient, msg string, seq uint64) *envelope.Envelope {
	return &envelope.Envelope{
		Type:      envelope.MSG,
		Payload:   []byte(msg),
		Timestamp: time.Now().UTC(),
		Seq:       seq,
	}
}

// sendPreparedMessage records the message, tracks it for retry, and sends it.
func (s *Service) sendPreparedMessage(addr *net.UDPAddr, env *envelope.Envelope, data []byte) error {
	recipientName := s.mesh.PeerLabel(addr.String())
	s.recordIfChat(s.mesh.Name(), recipientName, string(env.Payload), env.Checksum.Hex(),
		env.Timestamp.Format(time.RFC3339Nano), data)

	s.trackRetry(env.Checksum.Hex(), addr, data)
	if _, err := s.mesh.Conn.WriteToUDP(data, addr); err != nil {
		s.retryAck(env.Checksum.Hex())
		return log.Fail("send message", err, "remote", addr.String(), "peer", recipientName)
	}
	log.Info("message sent", "remote", addr.String(), "type", env.Type.String(), "peer", recipientName, "checksum", env.Checksum.Hex(), "bytes", len(data))
	return nil
}

// SendMsg sends a message to a known peer, pending or connected. A message
// sent to a pending peer is stored and replayed after its handshake.
// ErrRecordedOffline marks a fingerprint send recorded as failed
// for a currently unreachable accepted contact: the message is
// stored and revives at the next handshake, it is not lost.
var ErrRecordedOffline = errors.New("message recorded for offline peer")

func (s *Service) SendMsg(server string, msg string) error {
	if err := validateMessageContent(msg); err != nil {
		return err
	}
	if fingerprint, isFingerprint := parseFingerprint(server); isFingerprint {
		return s.sendByFingerprint(fingerprint, msg)
	}

	return s.sendByAddress(server, msg)
}

func (s *Service) sendByAddress(server, msg string) error {
	snapshot, key, err := s.mesh.ResolveKnownPeer(server, server)
	if err != nil {
		return err
	}
	env := s.buildAddressMessage(snapshot, key, msg)
	data, err := s.mesh.EncodeEnvelope(snapshot.Addr, env)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	if err := s.gateAddressEmission(snapshot, env, data); err != nil {
		return err
	}
	return s.sendPreparedMessage(snapshot.Addr, env, data)
}

// buildAddressMessage fills a MSG envelope for an address target with the
// key fingerprints once the peer key is learned.
func (s *Service) buildAddressMessage(snapshot mesh.PeerSnapshot, key, msg string) *envelope.Envelope {
	env := s.buildMessageEnvelope(s.mesh.PeerLabel(key), msg, s.addressSeq(snapshot))
	ownFingerprint, ownOK := s.ownSenderFingerprint()
	if snapshot.PubKey != nil && ownOK {
		env.SenderID = ownFingerprint
	}
	if snapshot.PubKey != nil {
		env.RecipientID = peerRecipientID(snapshot)
	}
	return env
}

// boundFingerprint parses a bound user fingerprint hex, reporting whether
// it is usable.
func boundFingerprint(userID string) (identity.Fingerprint, bool) {
	if userID == "" {
		return identity.Fingerprint{}, false
	}
	fp, err := identity.ParseFingerprintHex(userID)
	if err != nil {
		return identity.Fingerprint{}, false
	}
	return fp, true
}

// peerRecipientID returns the recipient fingerprint for an address send:
// the bound user fingerprint when known, else the transport fingerprint.
func peerRecipientID(snapshot mesh.PeerSnapshot) identity.Fingerprint {
	if fp, ok := boundFingerprint(snapshot.UserID); ok {
		return fp
	}
	return identity.FingerprintOf(snapshot.PubKey)
}

// sendByFingerprint delivers a message to a contact identified by its
// key fingerprint: the directory gives the endpoint, the envelope carries
// both key fingerprints. A miss starts a mesh search and fails the send.
func (s *Service) sendByFingerprint(fingerprint identity.Fingerprint, msg string) error {
	text := fingerprint.Hex()
	if err := s.gateFingerprintEmission(text, fingerprint, msg); err != nil {
		return err
	}
	addr, present := s.mesh.RemoteByFingerprint(text)
	if !present {
		s.mesh.SearchFingerprint(text)
		return s.recordOfflineSend(text, fingerprint, msg)
	}
	env, data, err := s.encodeFingerprintMessage(addr, text, fingerprint, msg)
	if err != nil {
		return err
	}
	return s.sendPreparedMessage(addr, env, data)
}

func (s *Service) encodeFingerprintMessage(addr *net.UDPAddr, text string, fingerprint identity.Fingerprint, msg string) (*envelope.Envelope, []byte, error) {
	env := s.buildMessageEnvelope(s.mesh.PeerLabel(addr.String()), msg, s.nextSeq(text))
	if ownFingerprint, ok := s.ownSenderFingerprint(); ok {
		env.SenderID = ownFingerprint
	}
	env.RecipientID = fingerprint
	data, err := s.mesh.EncodeEnvelope(addr, env)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal message: %w", err)
	}
	return env, data, nil
}

// emissionGate reports whether a message may be emitted toward the
// contact identified by fingerprint hex: a local contact row (any
// state) must exist. A store-less service can never hold a row, so it
// refuses every emission. A message store without a contact store
// (partial wiring, tests only) is not gated, mirroring admission.
func (s *Service) emissionGate(contactID string) error {
	if s.IsLocked() {
		return ErrUserLocked
	}
	if s.hasContacts() {
		_, found, err := s.contacts.GetContact(contactID)
		switch {
		case err != nil:
			return err
		case !found:
			return ErrContactNotFound
		}
		return nil
	}
	if !s.hasStore() {
		return ErrContactStoreUnavailable
	}
	return nil
}

// gateAddressEmission applies the contact row requirement to an
// address send whose peer key is learned; a key-less pending peer
// stays queueable and is gated again at resend time. On refusal the
// message is recorded failed, with no pending row and no emission.
func (s *Service) gateAddressEmission(snapshot mesh.PeerSnapshot, env *envelope.Envelope, data []byte) error {
	if snapshot.PubKey == nil {
		return nil
	}
	recipientID := hex.EncodeToString(env.RecipientID[:])
	if err := s.emissionGate(recipientID); err != nil {
		s.recordFailedEnvelope(env, data, s.mesh.PeerLabel(snapshot.Addr.String()))
		return err
	}
	return nil
}

// gateFingerprintEmission applies the contact row requirement to a
// fingerprint send before any mesh search; on refusal the message is
// recorded failed, with no pending row and no emission.
func (s *Service) gateFingerprintEmission(text string, fingerprint identity.Fingerprint, msg string) error {
	if err := s.emissionGate(text); err != nil {
		s.recordFailedSend(text, fingerprint, msg)
		return err
	}
	return nil
}

// recordFailedEnvelope stores an already-marshaled message as failed.
func (s *Service) recordFailedEnvelope(env *envelope.Envelope, data []byte, recipientName string) {
	s.recordIfChat(s.mesh.Name(), recipientName, string(env.Payload), env.Checksum.Hex(),
		env.Timestamp.Format(time.RFC3339Nano), data)
	s.markFailed(env.Checksum.Hex())
}

// peerRejected handles a mesh REJECT: a store-less peer refused our
// messages for unknown sender, so every pending send to it fails and
// its retry is cancelled. The mesh sends no HELLO back.
func (s *Service) peerRejected(remote *net.UDPAddr, reason uint8) {
	if reason == envelope.RejectContactRefused {
		s.dropRefusedOutgoing(remote)
		return
	}
	if reason != envelope.RejectUnknownSender {
		return
	}
	for _, checksum := range s.checksumsTo(remote) {
		s.markFailed(checksum)
	}
}

// dropRefusedOutgoing silently deletes our outgoing or candidate
// row for a peer that answered a resent offer with a refusal
// reject: the requester stops resending, with no refusal shown.
func (s *Service) dropRefusedOutgoing(remote *net.UDPAddr) {
	if !s.hasContacts() {
		return
	}
	publicKey, found := s.mesh.PubKeyByAddr(remote)
	if !found {
		return
	}
	contactID := mesh.FingerprintHex(publicKey)
	s.contactMu.Lock()
	defer s.contactMu.Unlock()
	s.dropOutgoingContactLocked(contactID)
}

func (s *Service) dropOutgoingContactLocked(contactID string) {
	contact, stored, err := s.contacts.GetContact(contactID)
	if err != nil {
		log.Error("contact lookup failed", "id", contactID, "error", err)
		return
	}
	if !stored || !pendingOfferState(contact.State) {
		return
	}
	if err := s.contacts.DeleteContact(contactID); err != nil {
		log.Error("delete refused outgoing contact failed", "id", contactID, "error", err)
		return
	}
	delete(s.offerSentAt, contactID)
	s.publishContact(contact)
}

// recordFailedSend stores an undeliverable message as failed so the UI
// shows it immediately instead of a pending row that can never resolve.
// The stored raw is signed (no remote endpoint: MSG carries none) so
// the revival resend at the next handshake passes verification.
func (s *Service) recordFailedSend(text string, fingerprint identity.Fingerprint, msg string) error {
	env := s.buildMessageEnvelope(text, msg, s.nextSeq(text))
	if ownFingerprint, ok := s.ownSenderFingerprint(); ok {
		env.SenderID = ownFingerprint
	}
	env.RecipientID = fingerprint
	raw, stored, err := s.encodeUndeliverable(env)
	if err != nil {
		return err
	}
	if err := s.recordIfChat(s.mesh.Name(), text, msg, stored.Checksum.Hex(),
		env.Timestamp.Format(time.RFC3339Nano), raw); err != nil {
		return fmt.Errorf("record undeliverable message: %w", err)
	}
	s.markFailed(stored.Checksum.Hex())
	return nil
}

func (s *Service) encodeUndeliverable(env *envelope.Envelope) ([]byte, *envelope.Envelope, error) {
	raw, err := s.mesh.EncodeEnvelope(nil, env)
	if err != nil {
		return nil, nil, fmt.Errorf("encode undeliverable message: %w", err)
	}
	stored, err := mesh.DecodeEnvelope(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("decode undeliverable message: %w", err)
	}
	return raw, stored, nil
}

func (s *Service) recordOfflineSend(text string, fingerprint identity.Fingerprint, msg string) error {
	if err := s.recordFailedSend(text, fingerprint, msg); err != nil {
		return err
	}
	return fmt.Errorf("%w: %w", ErrRecordedOffline, mesh.ErrPeerNotFound)
}

// parseFingerprint decodes a 32-hex-character key fingerprint.
func parseFingerprint(text string) (identity.Fingerprint, bool) {
	fingerprint, err := identity.ParseFingerprintHex(text)
	return fingerprint, err == nil
}

// ownFingerprintBytes returns this node's key fingerprint; ok is
// false when the node has no usable public key.
func ownFingerprintBytes(publicKey []byte) (identity.Fingerprint, bool) {
	if len(publicKey) != ed25519.PublicKeySize {
		return identity.Fingerprint{}, false
	}
	return identity.FingerprintOf(ed25519.PublicKey(publicKey)), true
}

// markDelivered flags the stored message identified by checksum as delivered.
func (s *Service) markDelivered(checksum string) {
	if checksum == "" {
		return
	}
	s.retryAck(checksum)
	if !s.hasStore() {
		return
	}
	if err := s.store.Deliver(checksum); err != nil {
		log.Error("failed to mark message delivered", "checksum", checksum, "error", err)
		return
	}
	log.Debug("message marked delivered", "checksum", checksum)
	s.mesh.Publish(mesh.EventMessageAck, ackPayload{Checksum: checksum})
}

func (s *Service) markFailed(checksum string) {
	if checksum == "" {
		return
	}
	s.retryAck(checksum)
	if !s.failStoredMessage(checksum) {
		return
	}
	log.Warn("message delivery failed", "checksum", checksum)
	s.mesh.Publish(mesh.EventMessageFailed, ackPayload{Checksum: checksum})
}

// failStoredMessage records the failure in the store and reports
// whether the failure event should be published.
func (s *Service) failStoredMessage(checksum string) bool {
	if !s.hasStore() {
		return true
	}
	changed, err := s.store.Fail(checksum)
	if err != nil {
		log.Error("failed to mark message failed", "checksum", checksum,
			"error", err)
		return false
	}
	return changed
}

func (s *Service) recordIfChat(sender, recipient, message, checksum, sentAt string, raw []byte) error {
	if !s.hasStore() {
		return nil
	}
	stored, inserted, err := s.store.Record(
		sender, recipient, message, checksum, sentAt, raw)
	if err != nil {
		return err // callers that promise storage must propagate
	}
	if inserted {
		s.mesh.Publish(mesh.EventMessage, stored)
	}
	return nil
}

// resendPending replays undelivered outgoing messages after a handshake.
// Retry-exhausted messages to the same peer revive and replay too.
// With a contact store, replay requires an ACCEPTED contact: nothing is
// sent to a peer that was never accepted (an unknown or pending contact
// keeps its messages until acceptation, which triggers the replay).
func (s *Service) resendPending(remote *net.UDPAddr, name, fingerprint string) {
	if s.IsLocked() || !s.hasStore() || fingerprint == "" {
		return
	}
	if !s.resendContactAccepted(fingerprint) {
		return
	}
	pending, err := s.store.Pending(fingerprint)
	if err != nil {
		log.Error("failed to list pending messages", "remote", remote.String(),
			"error", err)
		return
	}
	if err := s.emissionGate(fingerprint); err != nil {
		s.failMessages(pending)
		return
	}
	s.replayPendingList(remote, pending)
	s.reviveFailed(remote, fingerprint)
}

// replayPendingList renvoie une à une les enveloppes en attente.
func (s *Service) replayPendingList(remote *net.UDPAddr, pending []store.Message) {
	for _, message := range pending {
		s.resendOne(remote, message)
	}
}

// resendContactAccepted reports whether replays toward fingerprint are
// allowed: with a contact store, only an accepted contact is eligible.
// Without a contact store (partial wiring, tests), replay mirrors the
// emission gate (allowed when a message store exists).
func (s *Service) resendContactAccepted(fingerprint string) bool {
	if !s.hasContacts() {
		return true
	}
	contact, found, err := s.contacts.GetContact(fingerprint)
	if err != nil {
		log.Error("load contact for replay failed", "id", fingerprint, "error", err)
		return false
	}
	return found && contact.State == store.ContactStateAccepted
}

// replayAcceptedContact replays pending/failed messages once a contact
// becomes accepted and its peer is present.
func (s *Service) replayAcceptedContact(contactID string) {
	remote, present := s.mesh.RemoteByFingerprint(contactID)
	if !present {
		return
	}
	s.resendPending(remote, s.mesh.PeerLabel(remote.String()), contactID)
}

// reviveFailed re-queues this peer's retry-exhausted outgoing
// messages and replays them like pending ones. The receiver
// dedups by checksum and re-acks, terminating retries for good.
func (s *Service) reviveFailed(remote *net.UDPAddr, fingerprint string) {
	failed, err := s.store.FailedOutgoingTo(fingerprint)
	if err != nil {
		log.Error("failed to list failed messages", "remote", remote.String(),
			"error", err)
		return
	}
	for _, message := range failed {
		s.reviveOne(remote, message)
	}
}

func (s *Service) reviveOne(remote *net.UDPAddr, message store.Message) {
	if err := s.validatePendingEnvelope(message.RawEnvelope, message.Checksum); err != nil {
		log.Warn("failed message not revivable", "remote", remote.String(),
			"checksum", message.Checksum, "error", err)
		return
	}
	changed, err := s.store.Revive(message.Checksum)
	if err != nil {
		log.Error("failed to revive message", "remote", remote.String(),
			"checksum", message.Checksum, "error", err)
		return
	}
	if !changed {
		return
	}
	if err := s.resendValidatedEnvelope(remote, message.Checksum, message.RawEnvelope); err != nil {
		return
	}
}

// failMessages marks every pending message failed without resending.
func (s *Service) failMessages(pending []store.Message) {
	for _, message := range pending {
		s.markFailed(message.Checksum)
	}
}

// validatePendingEnvelope checks that a stored raw envelope is
// valid for resending.
func (s *Service) validatePendingEnvelope(raw []byte, checksum string) error {
	if len(raw) == 0 {
		return fmt.Errorf("empty raw envelope")
	}
	env, err := mesh.DecodeEnvelope(raw)
	if err != nil {
		return fmt.Errorf("decode envelope: %w", err)
	}
	return validateDecodedPending(env, raw, checksum)
}

func validateDecodedPending(env *envelope.Envelope, raw []byte, checksum string) error {
	if env.Type != envelope.MSG || env.Checksum.Hex() != checksum {
		return fmt.Errorf("envelope type or checksum mismatch")
	}
	if err := env.ValidateBinary(); err != nil {
		return fmt.Errorf("binary validation: %w", err)
	}
	if env.Flags&envelope.FlagsSigned == 0 {
		return fmt.Errorf("envelope is not signed")
	}
	if len(raw) > mesh.MaxMessageSize {
		return fmt.Errorf("envelope exceeds max size: %d > %d", len(raw), mesh.MaxMessageSize)
	}
	return nil
}

// resendValidatedEnvelope tracks a validated envelope for retry and sends it.
func (s *Service) resendValidatedEnvelope(remote *net.UDPAddr, checksum string, raw []byte) error {
	s.trackRetry(checksum, remote, raw)
	if _, err := s.mesh.Conn.WriteToUDP(raw, remote); err != nil {
		s.retryAck(checksum)
		log.Error("failed to resend pending message", "remote", remote.String(),
			"checksum", checksum, "error", err)
		return err
	}
	log.Info("message resent", "remote", remote.String(), "checksum", checksum, "reason", "handshake")
	return nil
}

func (s *Service) resendOne(remote *net.UDPAddr, message store.Message) {
	if err := s.validatePendingEnvelope(message.RawEnvelope, message.Checksum); err != nil {
		log.Warn("pending message invalid", "remote", remote.String(),
			"checksum", message.Checksum, "error", err)
		return
	}
	if err := s.resendValidatedEnvelope(remote, message.Checksum, message.RawEnvelope); err != nil {
		// error already logged
		return
	}
}

// validIncomingPayload rejects empty and invalid UTF-8 chat payloads.

// incomingRecord builds the store row with authenticated key fingerprints.

func (s *Service) sendMessageAck(remote *net.UDPAddr, checksum envelope.Checksum) error {
	return s.mesh.SendPayload(remote, envelope.MSG_ACK, envelope.EncodeAck(checksum))
}

// addressSeq returns the next emission seq for a peer whose key is
// learned; until then the message carries no sequence (0) and
// consumes nothing, so the fingerprint counter never duplicates.
func (s *Service) addressSeq(snapshot mesh.PeerSnapshot) uint64 {
	if snapshot.PubKey == nil {
		return 0
	}
	return s.nextSeq(mesh.FingerprintHex(snapshot.PubKey))
}
