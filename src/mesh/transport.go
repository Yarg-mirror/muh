package mesh

import (
	"crypto/ed25519"
	"fmt"
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/log"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/identity"
)

// udpSocket is the subset of net.UDPConn the server uses. Production
// passes a real *net.UDPConn; tests substitute a scripted fake.
type udpSocket interface {
	ReadFromUDP([]byte) (int, *net.UDPAddr, error)
	WriteToUDP([]byte, *net.UDPAddr) (int, error)
	SetReadDeadline(time.Time) error
	Close() error
	LocalAddr() net.Addr
}

var _ udpSocket = (*net.UDPConn)(nil)

func isHelloType(typ envelope.EnvelopeType) bool {
	return typ == envelope.HELLO || typ == envelope.HELLO_ACK
}

// peerFingerprint returns the fingerprint of remote's learned public key,
// or the zero fingerprint if remote has not presented one yet.
func (s *Server) peerFingerprint(remote *net.UDPAddr) [16]byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	peer, ok := s.peers[remote.String()]
	if !ok || !peer.hasPubKey {
		return [16]byte{}
	}
	return identity.Fingerprint(ed25519.PublicKey(peer.pubKey[:]))
}

// prepareSignedEnvelope assigns sender/recipient fingerprints and the
// signed flag, reporting whether signing applies.
func (s *Server) prepareSignedEnvelope(remote *net.UDPAddr, env *envelope.Envelope) bool {
	env.SenderID = s.endpointID(remote)
	env.RecipientID = envelope.Fingerprint(remote.String())
	if s.identity == nil {
		return false
	}
	env.SenderID = s.identity.ID()
	env.RecipientID = s.peerFingerprint(remote)
	env.Flags |= envelope.FlagsSigned
	return true
}

// appendEnvelopeSignature appends a signature trailer, or reports
// ErrMessageTooLarge when it would exceed the datagram cap.
func appendEnvelopeSignature(data []byte, signature []byte) ([]byte, error) {
	if len(data)+len(signature) > envelope.BinaryMaxSize {
		return nil, fmt.Errorf("signed envelope exceeds max size: %d > %d: %w", len(data)+len(signature), envelope.BinaryMaxSize, ErrMessageTooLarge)
	}
	return append(data, signature...), nil
}

func (s *Server) encodeEnvelope(remote *net.UDPAddr, env *envelope.Envelope) ([]byte, error) {
	signed := s.prepareSignedEnvelope(remote, env)
	data, err := env.MarshalBinary()
	if err != nil {
		return nil, err
	}
	if signed {
		env.Signature = s.identity.Sign(data)
		data, err = appendEnvelopeSignature(data, env.Signature)
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}

// decodeEnvelope parses the binary UDP envelope format.
func decodeEnvelope(data []byte) (*envelope.Envelope, error) {
	env := &envelope.Envelope{}
	if err := env.UnmarshalBinary(data); err != nil {
		return nil, err
	}
	return env, nil
}

// sendPayload builds an envelope of the given type and sends it.
func (s *Server) sendPayload(remote *net.UDPAddr, typ envelope.EnvelopeType, payload []byte) error {
	env := envelope.New(typ)
	env.Payload = payload
	return s.send(remote, env)
}

// SendPayload builds an envelope of the given type and sends it. It is
// the entry point exported for the messaging package.
func (s *Server) SendPayload(remote *net.UDPAddr, typ envelope.EnvelopeType, payload []byte) error {
	return s.sendPayload(remote, typ, payload)
}

// EncodeEnvelope marshals env, signing it when this node has an identity.
func (s *Server) EncodeEnvelope(remote *net.UDPAddr, env *envelope.Envelope) ([]byte, error) {
	return s.encodeEnvelope(remote, env)
}

// DecodeEnvelope parses the binary UDP envelope format.
func DecodeEnvelope(data []byte) (*envelope.Envelope, error) {
	return decodeEnvelope(data)
}

// send fills sender/recipient and writes the binary envelope.
// Single logging point for sends; callers must not re-log send failures.
func (s *Server) send(remote *net.UDPAddr, env *envelope.Envelope) error {
	env.Sender = s.name
	if env.Recipient == "" {
		env.Recipient = s.peerLabel(remote.String())
	}
	data, err := s.encodeEnvelope(remote, env)
	if err != nil {
		return log.Fail("marshal "+env.Type.String()+" envelope", err, "remote", remote.String())
	}
	if err := s.respond(remote, data); err != nil {
		return log.Fail("send "+env.Type.String(), err, "remote", remote.String())
	}
	log.Debug(env.Type.String()+" sent", "remote", remote.String(), "bytes", len(data))
	return nil
}

// respond writes one datagram. Logging lives in send, which knows the type.
func (s *Server) respond(remote *net.UDPAddr, data []byte) error {
	_, err := s.Conn.WriteToUDP(data, remote)
	return err
}
