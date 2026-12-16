package mesh

import (
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
)

// SetUserIdentity posè l'identité utilisateur déverrouillée (ou nil pour
// verrouiller). Après la pose, le binding USER_BINDING est diffusé aux
// pairs connectés ; à l'extinction, un HELLO est ré-émis car la clé
// utilisateur n'est plus annoncée.
func (s *Server) SetUserIdentity(id *identity.Identity) {
	if id == nil {
		s.userMu.Lock()
		s.userIdentity = nil
		s.userMu.Unlock()
		return
	}
	s.userMu.Lock()
	s.userIdentity = id
	s.userMu.Unlock()
	log.Info("user identity set", "user_id", FingerprintHex(id.PublicKey()))
	s.broadcastUserBinding()
}

// broadcastUserBinding envoie le binding aux pairs connectés.
func (s *Server) broadcastUserBinding() {
	userID := s.userIdentityOrNil()
	if userID == nil || s.identity == nil {
		return
	}
	peers := s.connectedPeerAddrs()
	for _, remote := range peers {
		s.sendUserBinding(remote, userID)
	}
}

// sendUserBinding envoie un USER_BINDING à un pair.
func (s *Server) sendUserBinding(remote *net.UDPAddr, userID *identity.Identity) bool {
	if userID == nil || s.identity == nil {
		return false
	}
	payload, err := encodeUserBindingPayload(userID, s.identity)
	if err != nil {
		log.Warn("USER_BINDING encode failed", "error", err)
		return false
	}
	if err := s.sendPayload(remote, envelope.USER_BINDING, payload); err != nil {
		log.Warn("USER_BINDING send failed", "remote", remote.String(), "error", err)
		return false
	}
	return true
}

// encodeUserBindingPayload signe et encode le binding (
// transport=identité éphémère, user=identité utilisateur).
func encodeUserBindingPayload(userID, transport *identity.Identity) ([]byte, error) {
	transportPub := transport.PublicKey()
	userPub := userID.PublicKey()
	userSig := userID.Sign(envelope.UserBindingMessage(userPub, transportPub))
	return envelope.EncodeUserBinding(envelope.UserBinding{
		UserPub: userPub, TransportPub: transportPub, UserSig: userSig,
	})
}

// userIdentityOrNil returns the current user identity (lock-protected).
func (s *Server) userIdentityOrNil() *identity.Identity {
	s.userMu.RLock()
	defer s.userMu.RUnlock()
	return s.userIdentity
}

// SendUserBindingTo envoie le binding courant à un pair précis (handshake).
func (s *Server) SendUserBindingTo(remote *net.UDPAddr) {
	userID := s.userIdentityOrNil()
	if userID == nil {
		return
	}
	s.sendUserBinding(remote, userID)
}
