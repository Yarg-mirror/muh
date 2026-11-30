package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
	"github.com/kane/uchat/src/web"
)

const (
	defaultPort         = 34567
	defaultPingInterval = 10 * time.Second
	defaultWebPort      = 8080
)

type config struct {
	port         int
	peers        string
	pingInterval time.Duration
	webPort      int
	dbPath       string
}

func main() {
	cfg := parseFlags()

	st, err := store.Open(cfg.dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open database: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	srv, err := server.New(cfg.port, st)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to start server: %v\n", err)
		os.Exit(1)
	}

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.webPort))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to listen on web port %d: %v\n", cfg.webPort, err)
		os.Exit(1)
	}

	connectPeers(srv, cfg.peers)
	go srv.Serve()
	go srv.StartPing(cfg.pingInterval)

	webServer := web.New(fmt.Sprintf(":%d", cfg.webPort), srv, st, srv)
	go func() {
		if err := webServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "web server error: %v\n", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	fmt.Println("shutdown signal received, exiting...")

	shutdownWeb(webServer)
	srv.Close()
}

func shutdownWeb(webServer *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := webServer.Shutdown(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "web server shutdown error: %v\n", err)
	}
}

func parseFlags() config {
	port := flag.Int("port", defaultPort, "UDP port to listen on")
	peers := flag.String("peers", "", "comma-separated peers (ip:port)")
	ping := flag.Duration("ping-interval", defaultPingInterval,
		"interval between ping messages")
	webPort := flag.Int("web-port", defaultWebPort, "HTTP web server port")
	db := flag.String("db", "uchat.db", "SQLite database path")
	flag.Parse()
	return config{
		port:         *port,
		peers:        *peers,
		pingInterval: *ping,
		webPort:      *webPort,
		dbPath:       *db,
	}
}

func connectPeers(srv *server.Server, peers string) {
	for _, p := range strings.Fields(strings.ReplaceAll(peers, ",", " ")) {
		if err := srv.Connect(p); err != nil {
			fmt.Fprintf(os.Stderr, "failed to connect to peer %s: %v\n", p, err)
		}
	}
}
