package server

import (
	"fmt"
	"log/slog"
	"net"
	"sort"
	"time"
)

// Recorder stores non-ping/pong messages (sent or received).
type Recorder interface {
	Record(sender, message string) error
}

// MaxMessageSize is the UDP read buffer size and maximum chat payload.
const MaxMessageSize = 1200

// Server is a UDP server that listens on its own port and exchanges
// messages with a list of peers (decentralized P2P).
type Server struct {
	Port     int
	Conn     *net.UDPConn
	peers    map[string]*net.UDPAddr
	recorder Recorder
}

// New creates a UDP server bound to the given port.
func New(port int, recorder Recorder) (*Server, error) {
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
	}
	slog.Info("UDP server created", "port", port)
	return s, nil
}

// Serve runs the receive loop and handles incoming messages.
func (s *Server) Serve() {
	slog.Info("UDP server listen loop started", "port", s.Port)
	buf := make([]byte, MaxMessageSize)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			slog.Error("UDP read error", "port", s.Port, "error", err)
			return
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

// Connect adds a peer server address to the peer list.
func (s *Server) Connect(server string) error {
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

// SendMsg sends msg to the peer at the given server address.
func (s *Server) SendMsg(server string, msg string) error {
	addr, ok := s.peers[server]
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

// StartPing sends a "ping" to every connected peer every interval.
func (s *Server) StartPing(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	slog.Info("ping loop started", "interval", interval.String())
	for range ticker.C {
		for server := range s.peers {
			if err := s.SendMsg(server, "ping"); err != nil {
				slog.Error("failed to send ping", "peer", server, "error", err)
			} else {
				slog.Debug("ping sent", "peer", server)
			}
		}
	}
}

// Respond sends data back to the sender of a message.
func (s *Server) Respond(remote *net.UDPAddr, data []byte) error {
	if _, err := s.Conn.WriteToUDP(data, remote); err != nil {
		slog.Error("failed to respond", "remote", remote.String(), "data", string(data), "error", err)
		return err
	}
	slog.Debug("response sent", "remote", remote.String(), "bytes", len(data), "data", string(data))
	s.recordIfChat(remote.String(), string(data))
	return nil
}

// Close closes the server connection.
func (s *Server) Close() error {
	if err := s.Conn.Close(); err != nil {
		slog.Error("failed to close UDP connection", "port", s.Port, "error", err)
		return err
	}
	slog.Info("UDP server closed", "port", s.Port)
	return nil
}

// Peers returns the sorted list of known peer addresses.
// Peers are sorted by port number numerically, then by address for ties.
func (s *Server) Peers() []string {
	type peerEntry struct {
		addr string
		port int
	}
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
