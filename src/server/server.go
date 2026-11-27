package server

import (
	"fmt"
	"net"
	"time"
)

// Server is a UDP server that listens on its own port and exchanges
// messages with a list of peers (decentralized P2P).
type Server struct {
	Port  int
	Conn  *net.UDPConn
	Peers map[string]*net.UDPAddr
}

// New creates a UDP server bound to the given port.
func New(port int) (*Server, error) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		return nil, fmt.Errorf("listen on udp:%d: %w", port, err)
	}
	return &Server{
		Port:  port,
		Conn:  conn,
		Peers: make(map[string]*net.UDPAddr),
	}, nil
}

// Serve runs the receive loop and answers ping messages.
func (s *Server) Serve() {
	fmt.Printf("UDP server listening on :%d\n", s.Port)
	buf := make([]byte, 4096)
	for {
		n, remote, err := s.Conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		msg := string(buf[:n])
		fmt.Printf("received %d bytes from %s: %s\n", n, remote, msg)
		if msg == "ping" {
			if err := s.Respond(remote, []byte("pong")); err != nil {
				fmt.Printf("failed to respond: %v\n", err)
			}
		}
	}
}

// Connect adds a peer server address to the peer list.
func (s *Server) Connect(server string) error {
	if _, ok := s.Peers[server]; ok {
		return nil
	}
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", server, err)
	}
	s.Peers[server] = addr
	return nil
}

// SendMsg sends msg to the peer at the given server address.
func (s *Server) SendMsg(server string, msg string) error {
	addr, ok := s.Peers[server]
	if !ok {
		return fmt.Errorf("server not connected to %s", server)
	}
	if _, err := s.Conn.WriteToUDP([]byte(msg), addr); err != nil {
		return err
	}
	fmt.Printf("sent %d bytes to %s: %s\n", len(msg), server, msg)
	return nil
}

// StartPing sends a "ping" to every connected peer every interval.
func (s *Server) StartPing(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		for server := range s.Peers {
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
	return nil
}

// Close closes the server connection.
func (s *Server) Close() error {
	return s.Conn.Close()
}
