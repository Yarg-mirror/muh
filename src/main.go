package main

import (
	"context"
	"flag"
	"fmt"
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

	srv := mustServer(cfg.port, st)
	defer srv.Close()

	run(cfg, srv, st)
}

func mustServer(port int, st *store.Store) *server.Server {
	srv, err := server.New(port, st)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to start server: %v\n", err)
		os.Exit(1)
	}
	return srv
}

func run(cfg config, srv *server.Server, st *store.Store) {
	connectPeers(srv, cfg.peers)
	go srv.Serve()
	go srv.StartPing(cfg.pingInterval)

	webServer := web.New(fmt.Sprintf(":%d", cfg.webPort), srv, st, srv)
	waitForShutdown(startWebServer(webServer))
	shutdownWeb(webServer)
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

func startWebServer(webServer *http.Server) <-chan error {
	errCh := make(chan error, 1)
	go func() {
		err := webServer.ListenAndServe()
		if err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()
	return errCh
}

func waitForShutdown(webErr <-chan error) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-webErr:
		fmt.Fprintf(os.Stderr, "web server error: %v\n", err)
		os.Exit(1)
	case <-sigCh:
		fmt.Println("shutdown signal received, exiting...")
	}
}

func shutdownWeb(webServer *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := webServer.Shutdown(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "web server shutdown error: %v\n", err)
	}
}
