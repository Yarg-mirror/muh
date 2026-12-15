package mesh

import (
	"net"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
)

// SetName changes the advertised node name at runtime: it
// validates the name, stores it under lock, then re-announces
// by HELLO to every connected peer.
func (s *Server) SetName(name string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	s.nameMu.Lock()
	s.name = name
	s.nameMu.Unlock()
	s.announceToConnected()
	return nil
}

func (s *Server) announceToConnected() {
	for _, info := range s.PeerInfos() {
		remote, err := net.ResolveUDPAddr("udp", info.Address)
		if err != nil {
			continue
		}
		if err := s.sendHello(remote, envelope.HELLO); err != nil {
			log.Warn("rename announcement failed",
				"remote", info.Address, "error", err)
		}
	}
}
