package server

import (
	"fmt"
	"net"
	"sort"
	"time"
)

// Recorder stores non-ping/pong messages (sent or received).
type Recorder interface {
	Record(sender, message string) error
}

// PeerLister lists the known peer addresses.
type PeerLister interface {
	Peers() []string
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
		return nil, fmt.Errorf("listen on udp:%d: %w", port, err)
	}
	return &Server{
		Port:     port,
		Conn:     conn,
		peers:    make(map[string]*net.UDPAddr),
		recorder: recorder,
	}, nil
}

// Serve runs the receive loop and handles incoming messages.
func (s *Server) Serve() {
	fmt.Printf("UDP server listening on :%d\n", s.Port)
	buf := make([]byte, MaxMessageSize)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		s.handle(remote, string(buf[:n]), n)
	}
}

func (s *Server) handle(remote *net.UDPAddr, msg string, n int) {
	fmt.Printf("received %d bytes from %s: %s\n", n, remote, msg)
	switch msg {
	case "ping":
		if err := s.Respond(remote, []byte("pong")); err != nil {
			fmt.Printf("failed to respond: %v\n", err)
		}
	case "pong":
		return
	default:
		s.recordIfChat(remote.String(), msg)
	}
}

// Connect adds a peer server address to the peer list.
func (s *Server) Connect(server string) error {
	if _, ok := s.peers[server]; ok {
		return nil
	}
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", server, err)
	}
	s.peers[server] = addr
	return nil
}

// SendMsg sends msg to the peer at the given server address.
func (s *Server) SendMsg(server string, msg string) error {
	addr, ok := s.peers[server]
	if !ok {
		return fmt.Errorf("server not connected to %s", server)
	}
	if _, err := s.Conn.WriteToUDP([]byte(msg), addr); err != nil {
		return err
	}
	fmt.Printf("sent %d bytes to %s: %s\n", len(msg), server, msg)
	s.recordIfChat(server, msg)
	return nil
}

// StartPing sends a "ping" to every connected peer every interval.
func (s *Server) StartPing(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		for server := range s.peers {
			if err := s.SendMsg(server, "ping"); err != nil {
				fmt.Printf("failed to send ping to %s: %v\n", server, err)
			}
		}
	}
}

// Respond sends data back to the sender of a message.
func (s *Server) Respond(remote *net.UDPAddr, data []byte) error {
	if _, err := s.Conn.WriteToUDP(data, remote); err != nil {
		return err
	}
	fmt.Printf("sent %d bytes to %s: %s\n", len(data), remote, data)
	s.recordIfChat(remote.String(), string(data))
	return nil
}

// Close closes the server connection.
func (s *Server) Close() error {
	return s.Conn.Close()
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
	return out
}

func (s *Server) recordIfChat(sender, msg string) {
	if msg == "ping" || msg == "pong" || s.recorder == nil {
		return
	}
	if err := s.recorder.Record(sender, msg); err != nil {
		fmt.Printf("failed to record message: %v\n", err)
	}
}
