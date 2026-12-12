package messaging

import (
	"crypto/ed25519"
	"encoding/hex"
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
	ownFingerprint, ownOK := ownFingerprintBytes(s.mesh.OwnPublicKey())
	if snapshot.PubKey != nil && ownOK {
		env.SenderID = ownFingerprint
	}
	if snapshot.PubKey != nil {
		env.RecipientID = identity.FingerprintOf(snapshot.PubKey)
	}
	return env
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
		s.recordFailedSend(text, fingerprint, msg)
		return mesh.ErrPeerNotFound
	}
	env, data, err := s.encodeFingerprintMessage(addr, text, fingerprint, msg)
	if err != nil {
		return err
	}
	return s.sendPreparedMessage(addr, env, data)
}

func (s *Service) encodeFingerprintMessage(addr *net.UDPAddr, text string, fingerprint identity.Fingerprint, msg string) (*envelope.Envelope, []byte, error) {
	env := s.buildMessageEnvelope(s.mesh.PeerLabel(addr.String()), msg, s.nextSeq(text))
	if ownFingerprint, ok := ownFingerprintBytes(s.mesh.OwnPublicKey()); ok {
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
	if reason != envelope.RejectUnknownSender {
		return
	}
	for _, checksum := range s.checksumsTo(remote) {
		s.markFailed(checksum)
	}
}

// recordFailedSend stores an undeliverable message as failed so the UI
// shows it immediately instead of a pending row that can never resolve.
func (s *Service) recordFailedSend(text string, fingerprint identity.Fingerprint, msg string) {
	env := s.buildMessageEnvelope(text, msg, s.nextSeq(text))
	if ownFingerprint, ok := ownFingerprintBytes(s.mesh.OwnPublicKey()); ok {
		env.SenderID = ownFingerprint
	}
	env.RecipientID = fingerprint
	raw, err := env.MarshalBinary()
	if err != nil {
		log.Error("failed to marshal undeliverable message", "error", err)
		return
	}
	stored, err := mesh.DecodeEnvelope(raw)
	if err != nil {
		log.Error("failed to decode undeliverable message", "error", err)
		return
	}
	s.recordIfChat(s.mesh.Name(), text, msg, stored.Checksum.Hex(),
		env.Timestamp.Format(time.RFC3339Nano), raw)
	s.markFailed(stored.Checksum.Hex())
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
	s.mesh.Publish(mesh.EventMessageAck, ackPayload{Checksum: checksum, Delivered: true})
}

func (s *Service) markFailed(checksum string) {
	if checksum == "" {
		return
	}
	s.retryAck(checksum)
	if s.hasStore() {
		changed, err := s.store.Fail(checksum)
		if err != nil {
			log.Error("failed to mark message failed", "checksum", checksum,
				"error", err)
			return
		}
		if !changed {
			return
		}
	}
	log.Warn("message delivery failed", "checksum", checksum)
	s.mesh.Publish(mesh.EventMessageFailed, ackPayload{Checksum: checksum, Delivered: false})
}

func (s *Service) recordIfChat(sender, recipient, message, checksum, sentAt string, raw []byte) {
	if !s.hasStore() {
		return
	}
	stored, inserted, err := s.store.Record(
		sender, recipient, message, checksum, sentAt, raw)
	if err != nil {
		return // store already logged the failure
	}
	if inserted {
		s.mesh.Publish(mesh.EventMessage, stored)
	}
}

// resendPending replays undelivered outgoing messages after a handshake.
func (s *Service) resendPending(remote *net.UDPAddr, name, fingerprint string) {
	if !s.hasStore() || fingerprint == "" {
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
	for _, message := range pending {
		s.resendOne(remote, message)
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
	if env.Type != envelope.MSG || env.Checksum.Hex() != checksum {
		return fmt.Errorf("envelope type or checksum mismatch")
	}
	if err := env.ValidateBinary(); err != nil {
		return fmt.Errorf("binary validation: %w", err)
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
func validIncomingPayload(remote *net.UDPAddr, env *envelope.Envelope, ctx mesh.DispatchContext) bool {
	if env.Payload == nil || ctx.SenderName == "" {
		return false
	}
	if !utf8.Valid(env.Payload) {
		log.Warn("invalid UTF-8 MSG payload", "remote", remote.String())
		return false
	}
	return true
}

// incomingRecord builds the store row with authenticated key fingerprints.
func (s *Service) incomingRecord(env *envelope.Envelope, data []byte, senderID, recipientID string, limbo bool, ctx mesh.DispatchContext) store.IncomingMessage {
	recipient := ctx.RecipientName
	if recipient == "" {
		recipient = s.mesh.Name()
	}
	return store.IncomingMessage{
		SenderID:    senderID,
		RecipientID: recipientID,
		Sender:      ctx.SenderName,
		Recipient:   recipient,
		Message:     string(env.Payload),
		Checksum:    env.Checksum.Hex(),
		SentAt:      env.Timestamp.Format(time.RFC3339Nano),
		RawEnvelope: append([]byte(nil), data...),
		Limbo:       limbo,
	}
}

func (s *Service) storeIncomingMessage(remote *net.UDPAddr, env *envelope.Envelope, data []byte, senderID, recipientID string, limbo bool, ctx mesh.DispatchContext) {
	if !validIncomingPayload(remote, env, ctx) {
		return
	}
	incoming := s.incomingRecord(env, data, senderID, recipientID, limbo, ctx)
	stored, inserted, err := s.store.RecordIncoming(incoming)
	if err != nil {
		return // store already logged the failure
	}
	if inserted && !limbo {
		s.mesh.Publish(mesh.EventMessage, stored)
	}
}

func (s *Service) sendMessageAck(remote *net.UDPAddr, checksum envelope.Checksum) error {
	return s.mesh.SendPayload(remote, envelope.MSG_ACK, envelope.EncodeAck(checksum))
}

func (s *Service) handleMsg(remote *net.UDPAddr, env *envelope.Envelope, data []byte, ctx mesh.DispatchContext) {
	if !s.hasStore() {
		// No storage: the message cannot be kept, so it is refused
		// explicitly instead of being acknowledged and lost.
		s.mesh.SendReject(remote, envelope.RejectUnknownSender)
		return
	}
	limbo, admitted, senderID, recipientID := s.admitIncomingSender(remote, env)
	if !admitted {
		return
	}
	s.storeIncomingMessage(remote, env, data, senderID, recipientID, limbo, ctx)
	if err := s.sendMessageAck(remote, env.Checksum); err != nil {
		return
	}
	s.markDelivered(env.Checksum.Hex())
}

func (s *Service) handleMsgAck(env *envelope.Envelope) {
	checksum, err := envelope.DecodeAck(env.Payload)
	if err != nil {
		log.Warn("invalid MSG_ACK payload", "error", err)
		return
	}
	s.markDelivered(checksum.Hex())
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
