package mesh

import (
	"crypto/ed25519"
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
)

func (s *Server) verifyEnvelope(remote *net.UDPAddr, env *envelope.Envelope, data []byte, bodies decodedBodies) bool {
	if s.identity == nil {
		return true
	}
	if isHelloType(env.Type) {
		return s.verifySignedHello(remote, env, data, bodies.hello)
	}
	if env.Type == envelope.USER_BINDING && bodies.binding != nil {
		return s.verifyUserBindingEnvelope(remote, env, data, bodies.binding.TransportPub)
	}
	_, ok := s.verifyCommon(remote, env, data, bodies.hello)
	return ok
}

// verifyUserBindingEnvelope verifies the envelope signature against the
// transport public key announced in the USER_BINDING payload (self-carrier).
func (s *Server) verifyUserBindingEnvelope(remote *net.UDPAddr, env *envelope.Envelope, data []byte, transportPub ed25519.PublicKey) bool {
	if !signedShapeOK(remote, env) {
		return false
	}
	if len(transportPub) != ed25519.PublicKeySize {
		log.Debug("USER_BINDING transport key size invalid", "remote", remote.String())
		return false
	}
	if !verifySignedData(remote, env, data, transportPub) {
		log.Debug("USER_BINDING envelope signature invalid", "remote", remote.String())
		return false
	}
	return true
}

func (s *Server) verifySignedHello(remote *net.UDPAddr, env *envelope.Envelope, data []byte, helloBody *envelope.HelloBody) bool {
	_, ok := s.verifyCommon(remote, env, data, helloBody)
	return ok
}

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

func signedShapeOK(remote *net.UDPAddr, env *envelope.Envelope) bool {
	if !env.Signed() {
		log.Debug("unsigned envelope rejected", "remote", remote.String(), "type", env.Type.String())
		return false
	}
	if env.Signature == nil {
		log.Debug("signed envelope missing signature trailer", "remote", remote.String(), "type", env.Type.String())
		return false
	}
	return true
}

func (s *Server) signingPubKey(remote *net.UDPAddr, env *envelope.Envelope, helloBody *envelope.HelloBody) (ed25519.PublicKey, bool) {
	helloType := isHelloType(env.Type)
	if helloType && helloBody != nil {
		return ed25519.PublicKey(helloBody.PubKey), true
	}
	if helloType {
		return nil, false
	}
	learned, ok := s.learnedPubKey(remote)
	if !ok {
		log.Debug("signed envelope from peer without learned key", "remote", remote.String(), "type", env.Type.String())
		return nil, false
	}
	return learned, true
}

func verifySignedData(remote *net.UDPAddr, env *envelope.Envelope, data []byte, pub ed25519.PublicKey) bool {
	signedData := data[:len(data)-ed25519.SignatureSize]
	if !identity.Verify(pub, signedData, env.Signature[:]) {
		log.Debug("signed envelope signature invalid", "remote", remote.String(), "type", env.Type.String())
		return false
	}
	return true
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

func (s *Server) rejectUnverified(remote *net.UDPAddr, env *envelope.Envelope) {
	if !env.Signed() {
		return
	}
	if !isHelloType(env.Type) {
		s.sendReject(remote, envelope.RejectUnknownPeer)
	}
}
