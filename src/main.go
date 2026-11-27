package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kane/uchat/src/server"
)

const (
	defaultPort    = 34567
	defaultPingInterval = 10 * time.Second
)

func main() {
	port := flag.Int("port", defaultPort, "UDP port to listen on")
	peers := flag.String("peers", "", "comma-separated list of peer addresses (ip:port,ip:port,...)")
	pingInterval := flag.Duration("ping-interval", defaultPingInterval, "interval between ping messages")
	flag.Parse()

	srv, err := server.New(*port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to start server: %v\n", err)
		os.Exit(1)
	}
	defer srv.Close()

	// Split on both commas and whitespace
	for _, p := range strings.Fields(strings.ReplaceAll(*peers, ",", " ")) {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if err := srv.Connect(p); err != nil {
			fmt.Fprintf(os.Stderr, "failed to connect to peer %s: %v\n", p, err)
		}
	}

	go srv.Serve()

	go srv.StartPing(*pingInterval)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	fmt.Println("shutdown signal received, exiting...")
}