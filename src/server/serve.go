package server

import (
	"crypto/ed25519"
	"errors"
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
)

func (s *Server) isServing() bool {
	s.serveMu.Lock()
	defer s.serveMu.Unlock()
	return s.serving
}

// beginServing marks the server as serving unless closed or already
// serving. It reports whether the caller now owns the serve loop.
func (s *Server) beginServing() bool {
	s.serveMu.Lock()
	defer s.serveMu.Unlock()
	if s.closed || s.serving {
		return false
	}
	s.serving = true
	return true
}

// nextDatagram reads one datagram into buffer, logging read errors and
// oversized packets. stop reports a read error (loop must end); an
// oversized packet returns a nil remote with stop false (skip it).
func (s *Server) nextDatagram(buffer []byte) (remote *net.UDPAddr, packet []byte, stop bool) {
	bytesRead, remote, err := s.Conn.ReadFromUDP(buffer)
	if err != nil {
		if !errors.Is(err, net.ErrClosed) {
			log.Error("UDP read error", "error", err)
		}
		return nil, nil, true
	}
	if bytesRead > MaxMessageSize {
		log.Debug("packet too large", "size", bytesRead, "max", MaxMessageSize, "remote", remote.String())
		return nil, nil, false
	}
	return remote, buffer[:bytesRead], false
}

func (s *Server) Serve() {
	if !s.beginServing() {
		return
	}
	defer close(s.serveDone)
	log.Info("UDP server listen loop started", "port", s.Port)
	buffer := make([]byte, maxUDPPayload)
	for {
		remote, packet, stop := s.nextDatagram(buffer)
		if stop {
			return
		}
		if remote != nil {
			s.handleDatagram(remote, packet)
		}
	}
}

// handleDatagram decodes, validates and routes one received datagram.
func (s *Server) handleDatagram(remote *net.UDPAddr, data []byte) {
	remoteStr := remote.String()
	env, ok := s.decodeAndValidate(remote, data)
	if !ok {
		return
	}
	if !s.admitDatagram(remote, env, data) {
		return
	}
	env.Sender = s.peerLabel(remoteStr)
	env.Recipient = s.name
	log.Debug("envelope received", "remote", remoteStr, "type", env.Type.String(), "sender", env.Sender, "seq", env.Seq)
	s.dispatchEnvelope(remote, env, data)
}

// decodeAndValidate decodes one datagram and validates its binary
// fields. It reports false (already logged) when either step fails.
func (s *Server) decodeAndValidate(remote *net.UDPAddr, data []byte) (*envelope.Envelope, bool) {
	env, err := decodeEnvelope(data)
	if err != nil {
		log.Debug("envelope decode failed", "remote", remote.String(), "error", err)
		return nil, false
	}
	if err := env.ValidateBinary(); err != nil {
		log.Debug("invalid binary envelope", "remote", remote.String(), "error", err)
		return nil, false
	}
	return env, true
}

// admitDatagram gates one validated envelope: endpoint discovery
// bypass, signature verification, then peer admission. It reports
// whether the envelope may be dispatched.
func (s *Server) admitDatagram(remote *net.UDPAddr, env *envelope.Envelope, data []byte) bool {
	// Handle endpoint discovery before fingerprint/peer checks.
	if s.handleEndpointDatagram(remote, env) {
		return true
	}
	if !s.verifyEnvelope(remote, env, data) {
		s.rejectUnverified(remote, env)
		return false
	}
	return s.admitPeer(remote, env)
}

// rejectUnverified answers a signed, well-formed envelope that failed
// signature verification with RejectUnknownPeer (non-HELLO types only).
func (s *Server) rejectUnverified(remote *net.UDPAddr, env *envelope.Envelope) {
	if !env.Signed() || len(env.Signature) != ed25519.SignatureSize {
		return
	}
	if !isHelloType(env.Type) {
		s.sendReject(remote, envelope.RejectUnknownPeer)
	}
}

// handleEndpointDatagram serves discovery types that bypass peer admission.
// It reports whether the datagram was consumed.
func (s *Server) handleEndpointDatagram(remote *net.UDPAddr, env *envelope.Envelope) bool {
	switch env.Type {
	case envelope.ENDPOINT_QUERY:
		s.handleEndpointQuery(remote, env)
		return true
	case envelope.ENDPOINT_REPLY:
		log.Debug("unsolicited endpoint reply", "remote", remote.String())
		return true
	}
	return false
}

// senderAndLocalIDs resolves the expected sender fingerprint and the
// local node ID for admission. With an identity configured they are key
// fingerprints; without one (fake test servers only) the historical
// endpoint fingerprints apply.
func (s *Server) senderAndLocalIDs(remote *net.UDPAddr, env *envelope.Envelope) ([16]byte, [16]byte) {
	expected := envelope.Fingerprint(remote.String())
	localID := s.endpointID(remote)
	if s.identity != nil {
		localID = s.ID()
		if isHelloType(env.Type) {
			if _, _, _, pub, err := envelope.DecodeHello(env.Payload); err == nil {
				if pub != nil {
					expected = identity.Fingerprint(ed25519.PublicKey(pub))
				}
			}
		} else {
			if pub, ok := s.learnedPubKey(remote); ok {
				expected = identity.Fingerprint(pub)
			}
		}
	}
	return expected, localID
}

// touchAndAdmit records peer activity and reports whether the sender
// is admitted: known-but-full peers and unknown non-HELLO senders are not.
func (s *Server) touchAndAdmit(remote *net.UDPAddr, env *envelope.Envelope, allowPending bool) bool {
	known, accepted := s.touchPeer(remote, allowPending)
	if known && !accepted {
		return false
	}
	if !known && env.Type != envelope.HELLO {
		s.rejectUnknownPeer(remote, env)
		return false
	}
	return true
}

// admitPeer verifies fingerprints and registers the sender when allowed.
func (s *Server) admitPeer(remote *net.UDPAddr, env *envelope.Envelope) bool {
	expected, localID := s.senderAndLocalIDs(remote, env)
	if env.SenderID != expected {
		log.Debug("sender ID mismatch", "remote", remote.String(),
			"got", env.SenderID, "expected", expected)
		return false
	}
	if env.RecipientID != ([16]byte{}) {
		if env.RecipientID != localID {
			log.Debug("recipient ID mismatch", "remote", remote.String(),
				"got", env.RecipientID, "expected", localID)
			return false
		}
	}
	allowPending := env.Type == envelope.HELLO ||
		env.Type == envelope.HELLO_ACK || env.Type == envelope.REJECT ||
		env.Type == envelope.GOODBYE
	return s.touchAndAdmit(remote, env, allowPending)
}

// learnedPubKey returns a copy of the public key learned for remote.
func (s *Server) learnedPubKey(remote *net.UDPAddr) (ed25519.PublicKey, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, peer := s.peerByAddrLocked(remote)
	if peer == nil {
		return nil, false
	}
	if !peer.hasPubKey {
		return nil, false
	}
	return ed25519.PublicKey(append([]byte(nil), peer.pubKey[:]...)), true
}

// verifyEnvelope is the single signature gate for every non-endpoint
// type. A server without identity (fake test servers only) skips it;
// real nodes always have one since New. HELLO types verify against the
// announced key; other types against the learned key of the sender.
func (s *Server) verifyEnvelope(remote *net.UDPAddr, env *envelope.Envelope, data []byte) bool {
	if s.identity == nil {
		return true
	}
	if isHelloType(env.Type) {
		return s.verifySignedHello(remote, env, data)
	}
	if isEndpointType(env.Type) {
		return true
	}
	pub, ok := s.verifyCommon(remote, env, data)
	if !ok {
		return false
	}
	return senderBoundToPubKey(remote, env, pub)
}

// senderBoundToPubKey reports whether env.SenderID is the fingerprint
// of the key that signed the envelope.
func senderBoundToPubKey(remote *net.UDPAddr, env *envelope.Envelope, pub ed25519.PublicKey) bool {
	if env.SenderID != identity.Fingerprint(pub) {
		log.Debug("signed envelope sender mismatch", "remote", remote.String(), "type", env.Type.String())
		return false
	}
	return true
}

// verifyCommon checks the signed flag, signature size, recipient binding
// and the Ed25519 signature itself, returning the key that signed.
// HELLO types pass the announced key; other types resolve the learned key.
func (s *Server) verifyCommon(remote *net.UDPAddr, env *envelope.Envelope, data []byte) (ed25519.PublicKey, bool) {
	if !signedShapeOK(remote, env) {
		return nil, false
	}
	pub, ok := s.signingPubKey(remote, env)
	if !ok {
		return nil, false
	}
	if !s.checkSignedRecipient(remote, env) {
		return nil, false
	}
	if !verifySignedData(remote, env, data, pub) {
		return nil, false
	}
	return pub, true
}

// signedShapeOK checks the signed flag and signature size of an envelope.
func signedShapeOK(remote *net.UDPAddr, env *envelope.Envelope) bool {
	if !env.Signed() {
		log.Debug("unsigned envelope rejected", "remote", remote.String(), "type", env.Type.String())
		return false
	}
	if len(env.Signature) != ed25519.SignatureSize {
		log.Debug("signed envelope has invalid signature size", "remote", remote.String(), "type", env.Type.String(), "size", len(env.Signature))
		return false
	}
	return true
}

// signingPubKey resolves the key that must have signed the envelope:
// the announced key for HELLO types, the learned key otherwise.
func (s *Server) signingPubKey(remote *net.UDPAddr, env *envelope.Envelope) (ed25519.PublicKey, bool) {
	if isHelloType(env.Type) {
		_, _, _, announced, err := envelope.DecodeHello(env.Payload)
		if err != nil {
			log.Debug("signed HELLO payload undecodable", "remote", remote.String(), "error", err)
			return nil, false
		}
		if announced == nil {
			log.Debug("signed HELLO announces no public key", "remote", remote.String())
			return nil, false
		}
		return ed25519.PublicKey(announced), true
	}
	learned, ok := s.learnedPubKey(remote)
	if !ok {
		log.Debug("signed envelope from peer without learned key", "remote", remote.String(), "type", env.Type.String())
		return nil, false
	}
	return learned, true
}

// checkSignedRecipient reports whether a bound recipient matches this node.
func (s *Server) checkSignedRecipient(remote *net.UDPAddr, env *envelope.Envelope) bool {
	if env.RecipientID != ([16]byte{}) && env.RecipientID != s.ID() {
		log.Debug("signed envelope recipient mismatch", "remote", remote.String(), "type", env.Type.String())
		return false
	}
	return true
}

// verifySignedData verifies the Ed25519 signature over the envelope
// bytes preceding the signature trailer.
func verifySignedData(remote *net.UDPAddr, env *envelope.Envelope, data []byte, pub ed25519.PublicKey) bool {
	signedData := data[:len(data)-len(env.Signature)]
	if !identity.Verify(pub, signedData, env.Signature) {
		log.Debug("signed envelope signature invalid", "remote", remote.String(), "type", env.Type.String())
		return false
	}
	return true
}

// verifySignedHello proves possession of the private key matching the
// public key announced in a HELLO/HELLO_ACK payload, and binds sender_id
// to that announced key. No legacy unsigned form is accepted.
func (s *Server) verifySignedHello(remote *net.UDPAddr, env *envelope.Envelope, data []byte) bool {
	pub, ok := s.verifyCommon(remote, env, data)
	if !ok {
		return false
	}
	want := identity.Fingerprint(pub)
	if env.SenderID != want {
		log.Debug("signed HELLO sender mismatch", "remote", remote.String())
		return false
	}
	return true
}

// rejectUnknownPeer answers a first-contact non-HELLO envelope: REJECT is
// silently ignored, anything else gets RejectUnknownPeer.
func (s *Server) rejectUnknownPeer(remote *net.UDPAddr, env *envelope.Envelope) {
	if env.Type == envelope.REJECT {
		log.Debug("REJECT from unknown peer ignored", "remote", remote.String())
		return
	}
	s.sendReject(remote, envelope.RejectUnknownPeer)
}

// dispatchEnvelope calls the handler for the envelope type.
func (s *Server) dispatchEnvelope(remote *net.UDPAddr, env *envelope.Envelope, data []byte) {
	if s.dispatchLifecycleEnvelope(remote, env) {
		return
	}
	switch env.Type {
	case envelope.MSG:
		s.handleMsg(remote, env, data)
	case envelope.MSG_ACK:
		s.handleMsgAck(env)
	case envelope.PEERS:
		s.handlePeerList(remote, env, false)
	case envelope.PEERS_ACK:
		s.handlePeerList(remote, env, true)
	case envelope.REJECT:
		s.handleRejectEnvelope(remote, env)
	default:
		log.Warn("unknown envelope type", "remote", remote.String(), "type", env.Type.String())
	}
}

// dispatchLifecycleEnvelope handles peer lifecycle types (HELLO,
// HELLO_ACK, PING, PONG, GOODBYE). It reports whether the type was handled.
func (s *Server) dispatchLifecycleEnvelope(remote *net.UDPAddr, env *envelope.Envelope) bool {
	switch env.Type {
	case envelope.HELLO:
		s.handleHello(remote, env)
	case envelope.HELLO_ACK:
		s.handleHelloAck(remote, env)
	case envelope.PING:
		s.handlePing(remote, env)
	case envelope.PONG:
		s.handlePong(remote, env)
	case envelope.GOODBYE:
		s.handleGoodbye(remote, env)
	default:
		return false
	}
	return true
}

func (s *Server) handleRejectEnvelope(remote *net.UDPAddr, env *envelope.Envelope) {
	reason, err := envelope.DecodeReject(env.Payload)
	if err != nil {
		log.Warn("invalid REJECT payload", "remote", remote.String(), "error", err)
		return
	}
	s.handleReject(remote, reason)
}
