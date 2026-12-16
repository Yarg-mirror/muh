package messaging

import (
	"net"
	"time"
	"unicode/utf8"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
)

func (s *Service) handleMsg(remote *net.UDPAddr, env *envelope.Envelope, data []byte, ctx mesh.DispatchContext) {
	if !s.messageReceptionAllowed(remote) {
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

// messageReceptionAllowed refuse explicitement un MSG quand le nœud est
// verrouillé (RejectUserUnauthenticated) ou sans store (RejectUnknownSender).
func (s *Service) messageReceptionAllowed(remote *net.UDPAddr) bool {
	if s.IsLocked() {
		s.mesh.SendReject(remote, envelope.RejectUserUnauthenticated)
		return false
	}
	if !s.hasStore() {
		s.mesh.SendReject(remote, envelope.RejectUnknownSender)
		return false
	}
	return true
}

func (s *Service) handleMsgAck(env *envelope.Envelope) {
	checksum, err := envelope.DecodeAck(env.Payload)
	if err != nil {
		log.Warn("invalid MSG_ACK payload", "error", err)
		return
	}
	s.markDelivered(checksum.Hex())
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
