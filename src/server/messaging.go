package server

import (
	"fmt"
	"github.com/kane/uchat/src/log"
	"math/rand/v2"
	"net"
	"time"

	"github.com/kane/uchat/src/envelope"
)

// SendMsg sends a message to a known peer, pending or connected. A message
// sent to a pending peer is stored and replayed after its handshake.
func (s *Server) SendMsg(server string, msg string) error {
	if msg == "" {
		return fmt.Errorf("message must not be empty")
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

	if _, err := s.Conn.WriteToUDP(data, peer.addr); err != nil {
		log.Error("failed to send message", "peer", server, "error", err)
		return err
	}
	log.Info("message sent", "peer", server, "bytes", len(data), "type", env.Type.String())
	return nil
}

func (s *Server) newPingJitter() time.Duration {
	if s.jitterMax <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(s.jitterMax) + 1))
}

// sendPing sends a PING envelope with the current timestamp.
func (s *Server) sendPing(remote *net.UDPAddr) error {
	env := envelope.New(envelope.PING)
	env.Timestamp = time.Now().UTC()
	return s.send(remote, env)
}

// markDelivered flags the stored message identified by checksum as delivered.
func (s *Server) markDelivered(checksum string) {
	if checksum == "" || s.recorder == nil {
		return
	}
	if err := s.recorder.Deliver(checksum); err != nil {
		log.Error("failed to mark message delivered", "checksum", checksum, "error", err)
		return
	}
	log.Debug("message marked delivered", "checksum", checksum)
	s.publish(EventMessageAck, ackPayload{Checksum: checksum, Delivered: true})
}

func (s *Server) recordIfChat(sender, recipient, msg, checksum, sentAt string, raw []byte) {
	if s.recorder == nil {
		return
	}
	stored, inserted, err := s.recorder.Record(
		sender, recipient, msg, checksum, sentAt, raw)
	if err != nil {
		return
	}
	if inserted {
		s.publish(EventMessage, stored)
	}
}

// resendPending replays undelivered outgoing messages after a handshake.
func (s *Server) resendPending(remote *net.UDPAddr, name string) {
	lister, ok := s.recorder.(PendingRecorder)
	if !ok {
		return
	}
	recipient := name
	if recipient == "" {
		recipient = remote.String()
	}
	pending, err := lister.Pending(s.name, recipient, remote.String())
	if err != nil {
		log.Error("failed to list pending messages", "remote", remote.String(),
			"error", err)
		return
	}
	for _, msg := range pending {
		if len(msg.RawEnvelope) == 0 {
			log.Warn("cannot resend message without raw envelope",
				"remote", remote.String(), "checksum", msg.Checksum)
			continue
		}
		env, err := decodeEnvelope(msg.RawEnvelope)
		if err != nil {
			log.Warn("cannot parse pending envelope", "remote", remote.String(),
				"checksum", msg.Checksum, "error", err)
			continue
		}
		if env.Type != envelope.MSG || env.Checksum != msg.Checksum {
			log.Warn("pending envelope does not match stored message",
				"remote", remote.String(), "checksum", msg.Checksum)
			continue
		}
		if err := env.ValidateBinary(); err != nil {
			log.Warn("pending binary checksum is invalid",
				"remote", remote.String(), "checksum", msg.Checksum, "error", err)
			continue
		}
		if len(msg.RawEnvelope) > MaxMessageSize {
			log.Warn("pending envelope exceeds max size",
				"remote", remote.String(), "checksum", msg.Checksum,
				"bytes", len(msg.RawEnvelope), "max", MaxMessageSize)
			continue
		}
		if _, err := s.Conn.WriteToUDP(msg.RawEnvelope, remote); err != nil {
			log.Error("failed to resend pending message", "remote", remote.String(),
				"checksum", msg.Checksum, "error", err)
			continue
		}
		log.Info("pending message resent", "remote", remote.String(),
			"checksum", msg.Checksum)
	}
}
