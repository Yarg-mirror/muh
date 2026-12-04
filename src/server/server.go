package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"sync"
	"time"
)

type Recorder interface {
	Record(sender, message string) error
}

const MaxMessageSize = 1200

// maxUDPPayload is the largest possible UDP datagram payload.
const maxUDPPayload = 65535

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

func New(port int, recorder Recorder, name string) (*Server, error) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		slog.Error("failed to listen on UDP port", "port", port, "error", err)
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
	slog.Info("UDP server created", "port", port, "name", name)
	return s, nil
}

func (s *Server) Serve() {
	slog.Info("UDP server listen loop started", "port", s.Port)
	// Read into a buffer large enough for any UDP datagram so oversized
	// packets are detected instead of silently truncated by ReadFromUDP.
	buf := make([]byte, maxUDPPayload)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return // intended shutdown
			}
			slog.Error("UDP read error", "port", s.Port, "error", err)
			continue
		}
		if n > MaxMessageSize {
			slog.Warn("udp datagram exceeds max message size, dropping",
				"remote", remote.String(), "bytes", n, "max", MaxMessageSize)
			continue
		}
		s.handle(remote, string(buf[:n]))
	}
}

func (s *Server) handle(remote *net.UDPAddr, msg string) {
	slog.Debug("message received", "remote", remote.String(), "bytes", len(msg), "msg", msg)
	switch msg {
	case "ping":
		slog.Debug("ping received", "remote", remote.String())
		if err := s.Respond(remote, []byte("pong")); err != nil {
			slog.Error("failed to respond to ping", "remote", remote.String(), "error", err)
		}
	case "pong":
		slog.Debug("pong received", "remote", remote.String())
		return
	default:
		s.recordIfChat(remote.String(), msg)
	}
}

func (s *Server) Connect(server string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.peers[server]; ok {
		slog.Debug("peer already known", "peer", server)
		return nil
	}
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		slog.Error("failed to resolve peer", "peer", server, "error", err)
		return fmt.Errorf("resolve %s: %w", server, err)
	}
	s.peers[server] = addr
	slog.Info("peer added", "peer", server)
	return nil
}

func (s *Server) Add(server string) error {
	return s.Connect(server)
}

func (s *Server) SendMsg(server string, msg string) error {
	if msg == "" {
		return fmt.Errorf("message must not be empty")
	}
	s.mu.RLock()
	addr, ok := s.peers[server]
	s.mu.RUnlock()
	if !ok {
		slog.Warn("send skipped: peer not connected", "peer", server)
		return fmt.Errorf("server not connected to %s", server)
	}
	if _, err := s.Conn.WriteToUDP([]byte(msg), addr); err != nil {
		slog.Error("failed to send message", "peer", server, "msg", msg, "error", err)
		return err
	}
	slog.Info("message sent", "peer", server, "bytes", len(msg), "msg", msg)
	s.recordIfChat(server, msg)
	return nil
}

func (s *Server) StartPing(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	slog.Info("ping loop started", "interval", interval.String())
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			peers := s.snapshotPeers()
			for _, peer := range peers {
				if err := s.SendMsg(peer, "ping"); err != nil {
					slog.Error("failed to send ping", "peer", peer, "error", err)
				} else {
					slog.Debug("ping sent", "peer", peer)
				}
			}
		}
	}
}

func (s *Server) Respond(remote *net.UDPAddr, data []byte) error {
	if _, err := s.Conn.WriteToUDP(data, remote); err != nil {
		slog.Error("failed to respond to remote", "remote", remote.String(), "data", string(data), "error", err)
		return err
	}
	slog.Debug("response sent", "remote", remote.String(), "bytes", len(data), "data", string(data))
	return nil
}

func (s *Server) snapshotPeers() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.peers))
	for addr := range s.peers {
		out = append(out, addr)
	}
	return out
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
	slog.Debug("peers listed", "count", len(out))
	return out
}

func (s *Server) recordIfChat(sender, msg string) {
	if msg == "ping" || msg == "pong" || s.recorder == nil {
		return
	}
	if err := s.recorder.Record(sender, msg); err != nil {
		slog.Error("failed to record message", "sender", sender, "msg", msg, "error", err)
	}
}

func (s *Server) Close() error {
	if err := s.Conn.Close(); err != nil {
		slog.Error("failed to close UDP connection", "port", s.Port, "error", err)
		return err
	}
	s.once.Do(func() { close(s.stopCh) })
	slog.Info("UDP server closed", "port", s.Port)
	return nil
}