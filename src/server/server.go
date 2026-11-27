package server

import (
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
)

// DefaultPort is the UDP port the server listens on.
const DefaultPort = 34567

// Start opens a UDP listener on DefaultPort and blocks until SIGINT/SIGTERM,
// then shuts down gracefully.
func Start() {
	addr := &net.UDPAddr{
		Port: DefaultPort,
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to listen on udp:%d: %v\n", DefaultPort, err)
		os.Exit(1)
	}
	defer conn.Close()

	fmt.Printf("UDP server listening on :%d\n", DefaultPort)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	// Receive loop runs in a goroutine so we can wait for the signal.
	go func() {
		buf := make([]byte, 4096)
		for {
			n, _, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			fmt.Printf("received %d bytes: %s\n", n, string(buf[:n]))
		}
	}()

	<-sigCh
	fmt.Println("shutdown signal received, exiting...")
}
