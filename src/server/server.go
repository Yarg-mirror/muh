package server

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"time"

	"github.com/kane/uchat/src/envelope"
	"github.com/kane/uchat/src/log"
)

const MaxMessageSize = 1200

const maxUDPPayload = 65535

// maxPeers is the maximum number of peers a single node may connect to.
const maxPeers = 10

type Server struct {
	Port     int
	Conn     *net.UDPConn
	peers    map[string]*net.UDPAddr
	recorder Recorder
	mu       sync.RWMutex
	stopCh   chan struct{}
	once     sync.Once
	name     string
}

type Recorder interface {
	Record(sender, message, checksum string) error
	Deliver(checksum string) error
}

func New(port int, recorder Recorder, name string) (*Server, error) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		log.Error("failed to listen on UDP port", "port", port, "error", err)
		return nil, fmt.Errorf("listen on udp:%d: %w", port, err)
	}
	s := &Server{
		Port:     port,
		Conn:     conn,
		peers:    make(map[string]*net.UDPAddr),
		recorder: recorder,
		stopCh:   make(chan struct{}),
		name:     name,
	}
	log.Info("UDP server created", "port", port, "name", name)
	return s, nil
}

func (s *Server) Serve() {
	log.Info("UDP server listen loop started", "port", s.Port)
	buf := make([]byte, maxUDPPayload)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			log.Error("UDP read error", "port", s.Port, "error", err)
			continue
		}

		env := &envelope.Envelope{}
		err = env.UnmarshalJSON(buf[:n])
		if err != nil {
			log.Debug("received non-envelope message, treating as chat", "remote", remote.String(), "bytes", n)
			s.handleRaw(remote, string(buf[:n]))
			continue
		}

		if err := env.Validate(); err != nil {
			log.Warn("invalid envelope checksum, dropping message", "remote", remote.String(), "error", err)
			continue
		}

		log.Debug("message received", "remote", remote.String(), "type", env.Type.String(), "seq", env.Seq)
		switch env.Type {
		case envelope.HELLO:
			if err := s.send(remote, envelope.New(envelope.HELLO)); err != nil {
				log.Error("failed to respond HELLO", "remote", remote.String(), "error", err)
			}
		case envelope.PING:
			log.Debug("PING received", "remote", remote.String())
			if err := s.send(remote, envelope.New(envelope.PONG)); err != nil {
				log.Error("failed to respond PONG", "remote", remote.String(), "error", err)
			}
		case envelope.PONG:
			log.Debug("PONG received", "remote", remote.String())
		case envelope.MSG:
			if env.Payload != nil && env.Sender != "" {
				s.recordIfChat(env.Sender, string(env.Payload), env.Checksum)
				ackEnv := envelope.New(envelope.ACK)
				ackEnv.Payload = []byte(env.Checksum)
				if err := s.send(remote, ackEnv); err != nil {
					log.Error("failed to send ACK", "remote", remote.String(), "error", err)
				} else {
					log.Info("ACK sent", "remote", remote.String(), "checksum", env.Checksum)
					s.markDelivered(env.Checksum)
				}
			}
		case envelope.ACK:
			checksum := string(env.Payload)
			if checksum != "" {
				s.markDelivered(checksum)
			}
		case envelope.PEERS:
			log.Debug("PEERS received", "remote", remote.String())
		default:
			log.Warn("unknown envelope type", "type", env.Type.String(), "remote", remote.String())
		}
	}
}

func (s *Server) handleRaw(remote *net.UDPAddr, msg string) {
	log.Debug("legacy raw message received", "remote", remote.String(), "bytes", len(msg))
	switch msg {
	case "ping":
		if err := s.Respond(remote, []byte("pong")); err != nil {
			log.Error("failed to respond to ping", "remote", remote.String(), "error", err)
		}
	case "pong":
	default:
		if len(msg) > MaxMessageSize {
			return
		}
		s.recordIfChat(remote.String(), msg, "")
	}
}

func (s *Server) SendMsg(server string, msg string) error {
	if msg == "" {
		return fmt.Errorf("message must not be empty")
	}
	if len(msg) > MaxMessageSize {
		return fmt.Errorf("message exceeds max size %d", MaxMessageSize)
	}

	env := &envelope.Envelope{
		Type:      envelope.MSG,
		Payload:   []byte(msg),
		Sender:    s.name,
		Timestamp: time.Now().UTC(),
		Seq:       0,
	}
	env.SetChecksum()
	data, _ := env.MarshalJSON()

	s.mu.RLock()
	addr, ok := s.peers[server]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("server not connected to %s", server)
	}

	// Record before writing: an ACK can arrive immediately and must find the row.
	s.recordIfChat(server, msg, env.Checksum)

	if _, err := s.Conn.WriteToUDP(data, addr); err != nil {
		log.Error("failed to send message", "peer", server, "error", err)
		return err
	}
	log.Info("message sent", "peer", server, "bytes", len(data), "type", env.Type.String())
	return nil
}

func (s *Server) StartPing(interval time.Duration) {
	log.Info("ping loop started", "interval", interval.String())
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				type target struct {
					name string
					addr *net.UDPAddr
				}
				s.mu.RLock()
				targets := make([]target, 0, len(s.peers))
				for name, addr := range s.peers {
					targets = append(targets, target{name: name, addr: addr})
				}
				s.mu.RUnlock()
				for _, t := range targets {
					env := envelope.New(envelope.PING)
					env.Sender = s.name
					env.SetChecksum()
					data, _ := env.MarshalJSON()
					if _, err := s.Conn.WriteToUDP(data, t.addr); err != nil {
						log.Error("failed to send ping", "peer", t.name, "error", err)
					} else {
						log.Debug("ping sent", "peer", t.name)
					}
				}
			}
		}
	}()

}

// send fills the envelope sender and checksum, then writes it to remote.
func (s *Server) send(remote *net.UDPAddr, env *envelope.Envelope) error {
	env.Sender = s.name
	env.SetChecksum()
	data, _ := env.MarshalJSON()
	return s.Respond(remote, data)
}

func (s *Server) Respond(remote *net.UDPAddr, data []byte) error {
	if _, err := s.Conn.WriteToUDP(data, remote); err != nil {
		log.Error("failed to respond to remote", "remote", remote.String(), "error", err)
		return err
	}
	log.Debug("response sent", "remote", remote.String(), "bytes", len(data))
	return nil
}

func (s *Server) Connect(server string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.peers[server]; ok {
		log.Debug("peer already known", "peer", server)
		return nil
	}
	if len(s.peers) >= maxPeers {
		return fmt.Errorf("maximum number of peers (%d) reached", maxPeers)
	}
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		log.Error("failed to resolve peer", "peer", server, "error", err)
		return fmt.Errorf("resolve %s: %w", server, err)
	}
	s.peers[server] = addr
	log.Info("peer added", "peer", server)
	return nil
}

func (s *Server) Peers() []string {
	type peerEntry struct {
		addr string
		port int
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries := make([]peerEntry, 0, len(s.peers))
	for addr, udpAddr := range s.peers {
		entries = append(entries, peerEntry{addr: addr, port: udpAddr.Port})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].port != entries[j].port {
			return entries[i].port < entries[j].port
		}
		return entries[i].addr < entries[j].addr
	})
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.addr)
	}
	log.Debug("peers listed", "count", len(out))
	return out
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
}

func (s *Server) recordIfChat(sender, msg, checksum string) {
	if msg == "ping" || msg == "pong" || s.recorder == nil {
		return
	}
	if err := s.recorder.Record(sender, msg, checksum); err != nil {
		log.Error("failed to record message", "sender", sender, "msg", msg, "checksum", checksum, "error", err)
	}
}

func (s *Server) Close() error {
	if err := s.Conn.Close(); err != nil {
		log.Error("failed to close UDP connection", "port", s.Port, "error", err)
		return err
	}
	s.once.Do(func() { close(s.stopCh) })
	log.Info("UDP server closed", "port", s.Port)
	return nil
}
