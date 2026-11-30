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

	// 1. Check UDP port early
	srv := mustServer(cfg.port, st)

	// 2. Check web port early
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.webPort))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to listen on web port %d: %v\n", cfg.webPort, err)
		os.Exit(1)
	}

	// 3. Start goroutines for both servers
	connectPeers(srv, cfg.peers)
	go srv.Serve()
	go srv.StartPing(cfg.pingInterval)

	webServer := web.New(fmt.Sprintf(":%d", cfg.webPort), srv, st, srv)
	go func() {
		if err := webServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "web server error: %v\n", err)
		}
	}()

	// 4. Wait for SIGINT/SIGTERM
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	fmt.Println("shutdown signal received, exiting...")

	// 5. Close web first, then UDP
	shutdownWeb(webServer)
	srv.Close()
}

func mustServer(port int, st *store.Store) *server.Server {
	srv, err := server.New(port, st)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to start server: %v\n", err)
		os.Exit(1)
	}
	return srv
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
