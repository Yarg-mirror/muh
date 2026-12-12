package mesh

import (
	"crypto/ed25519"
	"errors"
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
)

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

// nextDatagram reads one datagram, logging read errors and oversized drops.
// stop=true ends the loop; oversized returns nil remote with stop=false.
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

// decodedBodies carries payloads decoded once at dispatch entry,
// shared by signature verification, admission and handlers.
type decodedBodies struct {
	hello     *envelope.HelloBody
	goodbyeAt time.Time
}

func decodeDatagramBodies(remote *net.UDPAddr, env *envelope.Envelope) (decodedBodies, bool) {
	var bodies decodedBodies
	if isHelloType(env.Type) {
		body, err := envelope.DecodeHello(env.Payload)
		if err != nil {
			log.Debug("undecodable HELLO payload", "remote", remote.String(), "error", err)
			return bodies, false
		}
		bodies.hello = &body
	}
	if env.Type == envelope.GOODBYE {
		ts, err := envelope.DecodeGoodbye(env.Payload)
		if err != nil {
			log.Warn("invalid GOODBYE payload", "remote", remote.String(), "error", err)
			return bodies, false
		}
		bodies.goodbyeAt = ts
	}
	return bodies, true
}

func (s *Server) handleDatagram(remote *net.UDPAddr, data []byte) {
	remoteStr := remote.String()
	env, ok := s.decodeAndValidate(remote, data)
	if !ok {
		return
	}
	bodies, ok := decodeDatagramBodies(remote, env)
	if !ok {
		return
	}
	if !s.admitDatagram(remote, env, data, bodies) {
		return
	}
	ctx := DispatchContext{SenderName: s.peerLabel(remoteStr), RecipientName: s.name}
	log.Debug("envelope received", "remote", remoteStr, "type", env.Type.String(), "sender", ctx.SenderName, "seq", env.Seq)
	s.dispatchEnvelope(remote, env, data, bodies, ctx)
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

// admitDatagram gates an envelope: signature check, GOODBYE freshness
// window, then peer admission. Reports whether it may be dispatched.
func (s *Server) admitDatagram(remote *net.UDPAddr, env *envelope.Envelope, data []byte, bodies decodedBodies) bool {
	if !s.verifyEnvelope(remote, env, data, bodies.hello) {
		s.rejectUnverified(remote, env)
		return false
	}
	if env.Type == envelope.GOODBYE && !goodbyeFreshAt(remote, bodies.goodbyeAt) {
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

// admitPeer registers the sender when allowed. Header IDs are
// informational: signature and key pinning already proved the sender.
func (s *Server) admitPeer(remote *net.UDPAddr, env *envelope.Envelope) bool {
	allowPending := env.Type == envelope.HELLO ||
		env.Type == envelope.HELLO_ACK || env.Type == envelope.REJECT ||
		env.Type == envelope.GOODBYE
	return s.touchAndAdmit(remote, env, allowPending)
}

func (s *Server) learnedPubKey(remote *net.UDPAddr) (ed25519.PublicKey, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, peer := s.peerByAddrLocked(remote)
	if peer == nil {
		return nil, false
	}
	if peer.pubKey == nil {
		return nil, false
	}
	return append(ed25519.PublicKey(nil), peer.pubKey...), true
}

// verifyEnvelope is the single signature gate for non-endpoint types.
// HELLO verifies against the announced key, others the learned key.
func (s *Server) verifyEnvelope(remote *net.UDPAddr, env *envelope.Envelope, data []byte, helloBody *envelope.HelloBody) bool {
	if s.identity == nil {
		return true
	}
	if isHelloType(env.Type) {
		return s.verifySignedHello(remote, env, data, helloBody)
	}
	_, ok := s.verifyCommon(remote, env, data, helloBody)
	return ok
}

// verifyCommon checks signed flag, signature size, recipient binding and
// the Ed25519 signature, returning the signing key (announced or learned).
func (s *Server) verifyCommon(remote *net.UDPAddr, env *envelope.Envelope, data []byte, helloBody *envelope.HelloBody) (ed25519.PublicKey, bool) {
	if !signedShapeOK(remote, env) {
		return nil, false
	}
	pub, ok := s.signingPubKey(remote, env, helloBody)
	if !ok {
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
func (s *Server) signingPubKey(remote *net.UDPAddr, env *envelope.Envelope, helloBody *envelope.HelloBody) (ed25519.PublicKey, bool) {
	if isHelloType(env.Type) {
		if helloBody == nil {
			return nil, false
		}
		return ed25519.PublicKey(helloBody.PubKey), true
	}
	learned, ok := s.learnedPubKey(remote)
	if !ok {
		log.Debug("signed envelope from peer without learned key", "remote", remote.String(), "type", env.Type.String())
		return nil, false
	}
	return learned, true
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

// verifySignedHello proves possession of the announced HELLO key and
// binds sender_id to it. No legacy unsigned form is accepted.
func (s *Server) verifySignedHello(remote *net.UDPAddr, env *envelope.Envelope, data []byte, helloBody *envelope.HelloBody) bool {
	_, ok := s.verifyCommon(remote, env, data, helloBody)
	return ok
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

// SetHooks installs the mesh-to-messaging callbacks. Call it once at
// startup, before Serve.
func (s *Server) SetHooks(hooks Hooks) {
	s.hooks = hooks
}

// envelopeHandler is the uniform dispatch signature: every handler
// receives the raw datagram and the once-decoded bodies.
type envelopeHandler func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, data []byte, bodies decodedBodies, ctx DispatchContext)

func peerListHandler(ack bool) envelopeHandler {
	return func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, _ []byte, _ decodedBodies, _ DispatchContext) {
		s.handlePeerList(remote, env, ack)
	}
}

func messageHandler(s *Server, remote *net.UDPAddr, env *envelope.Envelope, data []byte, _ decodedBodies, ctx DispatchContext) {
	if s.hooks.OnMessage != nil {
		s.hooks.OnMessage(remote, env, data, ctx)
	}
}

var envelopeHandlers = map[envelope.EnvelopeType]envelopeHandler{
	envelope.HELLO: func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, _ []byte, bodies decodedBodies, _ DispatchContext) {
		s.handleHello(remote, bodies.hello)
	},
	envelope.HELLO_ACK: func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, _ []byte, bodies decodedBodies, _ DispatchContext) {
		s.handleHelloAck(remote, bodies.hello)
	},
	envelope.PING: func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, _ []byte, _ decodedBodies, _ DispatchContext) {
		s.handlePing(remote, env)
	},
	envelope.PONG: func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, _ []byte, _ decodedBodies, _ DispatchContext) {
		s.handlePong(remote, env)
	},
	envelope.GOODBYE: func(s *Server, remote *net.UDPAddr, _ *envelope.Envelope, _ []byte, bodies decodedBodies, _ DispatchContext) {
		s.handleGoodbye(remote, bodies.goodbyeAt)
	},
	envelope.PEERS:     peerListHandler(false),
	envelope.PEERS_ACK: peerListHandler(true),
	envelope.REJECT: func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, _ []byte, _ decodedBodies, _ DispatchContext) {
		s.handleRejectEnvelope(remote, env)
	},
	envelope.MSG:               messageHandler,
	envelope.MSG_ACK:           messageHandler,
	envelope.CONTACT_OFFER:     messageHandler,
	envelope.CONTACT_OFFER_ACK: messageHandler,
	envelope.SEARCH_PEER: func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, _ []byte, _ decodedBodies, _ DispatchContext) {
		s.handleSearchPeer(remote, env)
	},
	envelope.SEARCH_PEER_ACK: func(s *Server, remote *net.UDPAddr, env *envelope.Envelope, _ []byte, _ decodedBodies, _ DispatchContext) {
		s.handleSearchPeerAck(remote, env)
	},
}

var knownEnvelopeTypes = []envelope.EnvelopeType{
	envelope.HELLO, envelope.PING, envelope.PONG, envelope.MSG, envelope.MSG_ACK,
	envelope.PEERS, envelope.HELLO_ACK, envelope.REJECT, envelope.PEERS_ACK, envelope.GOODBYE,
	envelope.CONTACT_OFFER, envelope.CONTACT_OFFER_ACK, envelope.SEARCH_PEER, envelope.SEARCH_PEER_ACK,
}

func init() {
	for _, typ := range knownEnvelopeTypes {
		if envelopeHandlers[typ] == nil {
			panic("missing envelope handler for " + typ.String())
		}
	}
}

// dispatchEnvelope calls the registered handler for the envelope type.
func (s *Server) dispatchEnvelope(remote *net.UDPAddr, env *envelope.Envelope, data []byte, bodies decodedBodies, ctx DispatchContext) {
	handler, ok := envelopeHandlers[env.Type]
	if !ok {
		log.Warn("unknown envelope type", "remote", remote.String(), "type", env.Type.String())
		return
	}
	handler(s, remote, env, data, bodies, ctx)
}

func (s *Server) handleRejectEnvelope(remote *net.UDPAddr, env *envelope.Envelope) {
	reason, err := envelope.DecodeReject(env.Payload)
	if err != nil {
		log.Warn("invalid REJECT payload", "remote", remote.String(), "error", err)
		return
	}
	s.handleReject(remote, reason)
}
