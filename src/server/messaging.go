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

// SendMsg sends a message to a known peer, pending or connected. A message
// sent to a pending peer is stored and replayed after its handshake.
func (s *Server) SendMsg(server string, msg string) error {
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

	key := server
	s.mu.RLock()
	peer, ok := s.peers[key]
	s.mu.RUnlock()
	if !ok {
		addr, err := net.ResolveUDPAddr("udp", server)
		if err != nil || !validPeerTarget(addr) {
			return fmt.Errorf("%w: %s", ErrInvalidPeerAddress, server)
		}
		key = addr.String()
		s.mu.RLock()
		peer, ok = s.peers[key]
		s.mu.RUnlock()
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrPeerNotFound, server)
	}

	recipient := s.peerLabel(key)
	env := &envelope.Envelope{
		Type:      envelope.MSG,
		Payload:   []byte(msg),
		Sender:    s.name,
		Recipient: recipient,
		Timestamp: time.Now().UTC(),
		Seq:       0,
	}
	data, err := s.encodeEnvelope(peer.addr, env)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}

	// Record before writing: a MSG_ACK can arrive immediately and must find the row.
	s.recordIfChat(env.Sender, recipient, msg, env.Checksum,
		env.Timestamp.Format(time.RFC3339Nano), data)

	s.trackRetry(env.Checksum, peer.addr, data)
	if _, err := s.Conn.WriteToUDP(data, peer.addr); err != nil {
		s.retryAck(env.Checksum)
		log.Error("failed to send message", "peer", server, "error", err)
		return err
	}
	log.Info("message sent", "peer", server, "bytes", len(data), "type", env.Type.String())
	return nil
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

// resendOne validates and writes one stored message.
func (s *Server) resendOne(remote *net.UDPAddr, message store.Message) {
	if len(message.RawEnvelope) == 0 {
		log.Warn("cannot resend message without raw envelope",
			"remote", remote.String(), "checksum", message.Checksum)
		return
	}
	env, err := decodeEnvelope(message.RawEnvelope)
	if err != nil {
		log.Warn("cannot parse pending envelope", "remote", remote.String(),
			"checksum", message.Checksum, "error", err)
		return
	}
	if env.Type != envelope.MSG || env.Checksum != message.Checksum {
		log.Warn("pending envelope does not match stored message",
			"remote", remote.String(), "checksum", message.Checksum)
		return
	}
	if err := env.ValidateBinary(); err != nil {
		log.Warn("pending binary checksum is invalid",
			"remote", remote.String(), "checksum", message.Checksum, "error", err)
		return
	}
	if len(message.RawEnvelope) > MaxMessageSize {
		log.Warn("pending envelope exceeds max size",
			"remote", remote.String(), "checksum", message.Checksum,
			"bytes", len(message.RawEnvelope), "max", MaxMessageSize)
		return
	}
	s.trackRetry(message.Checksum, remote, message.RawEnvelope)
	if _, err := s.Conn.WriteToUDP(message.RawEnvelope, remote); err != nil {
		s.retryAck(message.Checksum)
		log.Error("failed to resend pending message", "remote", remote.String(),
			"checksum", message.Checksum, "error", err)
		return
	}
	log.Info("pending message resent", "remote", remote.String(),
		"checksum", message.Checksum)
}

// handleMsg stores the message, sends MSG_ACK, and marks delivered.
func (s *Server) handleMsg(remote *net.UDPAddr, env *envelope.Envelope, data []byte) {
	if env.Payload != nil && env.Sender != "" {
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
		ackData, err := envelope.EncodeAck(env.Checksum)
		if err != nil {
			log.Error("failed to encode MSG_ACK payload", "remote", remote.String(), "error", err)
			return
		}
		if err := s.sendPayload(remote, envelope.MSG_ACK, ackData); err != nil {
			log.Error("failed to send MSG_ACK", "remote", remote.String(), "error", err)
		} else {
			log.Info("MSG_ACK sent", "remote", remote.String(), "checksum", env.Checksum)
			s.markDelivered(env.Checksum)
		}
	}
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
