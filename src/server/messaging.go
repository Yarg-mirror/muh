package server

import (
	"fmt"
	"github.com/kane/uchat/src/log"
	"net"
	"time"
	"unicode/utf8"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/store"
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

// resolvePeerAddress parses a server string into a UDP address and returns
// its canonical string key.
func resolvePeerAddress(server string) (*net.UDPAddr, string, error) {
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil || !validPeerTarget(addr) {
		return nil, "", fmt.Errorf("%w: %s", ErrInvalidPeerAddress, server)
	}
	return addr, addr.String(), nil
}

// findOrResolvePeer looks up a peer by key, and if not found, resolves the
// server string and looks up by the resolved key.
func (s *Server) findOrResolvePeer(key, server string) (*peer, string, error) {
	s.mu.RLock()
	peer, ok := s.peers[key]
	s.mu.RUnlock()
	if ok {
		return peer, key, nil
	}
	_, resolvedKey, err := resolvePeerAddress(server)
	if err != nil {
		return nil, "", err
	}
	s.mu.RLock()
	peer, ok = s.peers[resolvedKey]
	s.mu.RUnlock()
	if !ok {
		return nil, "", fmt.Errorf("%w: %s", ErrPeerNotFound, server)
	}
	return peer, resolvedKey, nil
}

// buildMessageEnvelope creates a MSG envelope for the given parameters.
func (s *Server) buildMessageEnvelope(recipient, msg string) *envelope.Envelope {
	return &envelope.Envelope{
		Type:      envelope.MSG,
		Payload:   []byte(msg),
		Sender:    s.name,
		Recipient: recipient,
		Timestamp: time.Now().UTC(),
		Seq:       0,
	}
}

// sendPreparedMessage records the message, tracks it for retry, and sends it.
func (s *Server) sendPreparedMessage(peer *peer, env *envelope.Envelope, data []byte) error {
	s.recordIfChat(env.Sender, env.Recipient, string(env.Payload), env.Checksum,
		env.Timestamp.Format(time.RFC3339Nano), data)

	s.trackRetry(env.Checksum, peer.addr, data)
	if _, err := s.Conn.WriteToUDP(data, peer.addr); err != nil {
		s.retryAck(env.Checksum)
		log.Error("failed to send message", "peer", env.Recipient, "error", err)
		return err
	}
	log.Info("message sent", "peer", env.Recipient, "bytes", len(data), "type", env.Type.String())
	return nil
}

// SendMsg sends a message to a known peer, pending or connected. A message
// sent to a pending peer is stored and replayed after its handshake.
func (s *Server) SendMsg(server string, msg string) error {
	if err := validateMessageContent(msg); err != nil {
		return err
	}

	peer, key, err := s.findOrResolvePeer(server, server)
	if err != nil {
		return err
	}

	recipient := s.peerLabel(key)
	env := s.buildMessageEnvelope(recipient, msg)

	data, err := s.encodeEnvelope(peer.addr, env)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}

	return s.sendPreparedMessage(peer, env, data)
}

// markDelivered flags the stored message identified by checksum as delivered.
func (s *Server) markDelivered(checksum string) {
	if checksum == "" {
		return
	}
	s.retryAck(checksum)
	if s.store == nil {
		return
	}
	if err := s.store.Deliver(checksum); err != nil {
		log.Error("failed to mark message delivered", "checksum", checksum, "error", err)
		return
	}
	log.Debug("message marked delivered", "checksum", checksum)
	s.publish(EventMessageAck, ackPayload{Checksum: checksum, Delivered: true})
}

// markFailed records that retries were exhausted and publishes the failure.
func (s *Server) markFailed(checksum string) {
	if checksum == "" {
		return
	}
	s.retryAck(checksum)
	if s.store != nil {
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
	s.publish(EventMessageFailed, ackPayload{Checksum: checksum, Delivered: false})
}

func (s *Server) recordIfChat(sender, recipient, message, checksum, sentAt string, raw []byte) {
	if s.store == nil {
		return
	}
	stored, inserted, err := s.store.Record(
		sender, recipient, message, checksum, sentAt, raw)
	if err != nil {
		log.Error("failed to record message", "sender", sender,
			"recipient", recipient, "checksum", checksum, "error", err)
		return
	}
	if inserted {
		s.publish(EventMessage, stored)
	}
}

// resendPending replays undelivered outgoing messages after a handshake.
func (s *Server) resendPending(remote *net.UDPAddr, name string) {
	if s.store == nil {
		return
	}
	recipient := name
	if recipient == "" {
		recipient = remote.String()
	}
	pending, err := s.store.Pending(s.name, recipient, remote.String())
	if err != nil {
		log.Error("failed to list pending messages", "remote", remote.String(),
			"error", err)
		return
	}
	for _, message := range pending {
		s.resendOne(remote, message)
	}
}

// validatePendingEnvelope checks that a stored raw envelope is valid for resending.
// Returns the decoded envelope on success.
func (s *Server) validatePendingEnvelope(raw []byte, checksum string) (*envelope.Envelope, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty raw envelope")
	}
	env, err := decodeEnvelope(raw)
	if err != nil {
		return nil, fmt.Errorf("decode envelope: %w", err)
	}
	if env.Type != envelope.MSG || env.Checksum != checksum {
		return nil, fmt.Errorf("envelope type or checksum mismatch")
	}
	if err := env.ValidateBinary(); err != nil {
		return nil, fmt.Errorf("binary validation: %w", err)
	}
	if len(raw) > MaxMessageSize {
		return nil, fmt.Errorf("envelope exceeds max size: %d > %d", len(raw), MaxMessageSize)
	}
	return env, nil
}

// resendValidatedEnvelope tracks a validated envelope for retry and sends it.
func (s *Server) resendValidatedEnvelope(remote *net.UDPAddr, checksum string, raw []byte) error {
	s.trackRetry(checksum, remote, raw)
	if _, err := s.Conn.WriteToUDP(raw, remote); err != nil {
		s.retryAck(checksum)
		log.Error("failed to resend pending message", "remote", remote.String(),
			"checksum", checksum, "error", err)
		return err
	}
	log.Info("pending message resent", "remote", remote.String(), "checksum", checksum)
	return nil
}

// resendOne validates and writes one stored message.
func (s *Server) resendOne(remote *net.UDPAddr, message store.Message) {
	env, err := s.validatePendingEnvelope(message.RawEnvelope, message.Checksum)
	if err != nil {
		log.Warn("cannot resend pending message", "remote", remote.String(),
			"checksum", message.Checksum, "error", err)
		return
	}
	_ = env // validated, not used further
	if err := s.resendValidatedEnvelope(remote, message.Checksum, message.RawEnvelope); err != nil {
		// error already logged
		return
	}
}

// storeIncomingMessage records an incoming message and publishes the event.
func (s *Server) storeIncomingMessage(remote *net.UDPAddr, env *envelope.Envelope, data []byte) {
	if env.Payload == nil || env.Sender == "" {
		return
	}
	if !utf8.Valid(env.Payload) {
		log.Warn("invalid UTF-8 MSG payload ignored", "remote", remote.String())
		return
	}
	recipient := env.Recipient
	if recipient == "" {
		recipient = s.name
	}
	raw := append([]byte(nil), data...)
	s.recordIfChat(env.Sender, recipient, string(env.Payload),
		env.Checksum, env.Timestamp.Format(time.RFC3339Nano), raw)
}

// sendMessageAck encodes and sends a MSG_ACK to the remote peer.
func (s *Server) sendMessageAck(remote *net.UDPAddr, checksum string) error {
	ackData, err := envelope.EncodeAck(checksum)
	if err != nil {
		return fmt.Errorf("encode MSG_ACK: %w", err)
	}
	return s.sendPayload(remote, envelope.MSG_ACK, ackData)
}

// markMessageDelivered marks the message as delivered in the store and publishes the event.
func (s *Server) markMessageDelivered(checksum string) {
	s.markDelivered(checksum)
}

// handleMsg stores the message, sends MSG_ACK, and marks delivered.
func (s *Server) handleMsg(remote *net.UDPAddr, env *envelope.Envelope, data []byte) {
	s.storeIncomingMessage(remote, env, data)
	if err := s.sendMessageAck(remote, env.Checksum); err != nil {
		log.Error("failed to send MSG_ACK", "remote", remote.String(), "error", err)
		return
	}
	log.Info("MSG_ACK sent", "remote", remote.String(), "checksum", env.Checksum)
	s.markMessageDelivered(env.Checksum)
}

// handleMsgAck marks the message as delivered.
func (s *Server) handleMsgAck(env *envelope.Envelope) {
	checksum, err := envelope.DecodeAck(env.Payload)
	if err != nil {
		log.Warn("invalid MSG_ACK payload", "error", err)
		return
	}
	s.markDelivered(checksum)
}
