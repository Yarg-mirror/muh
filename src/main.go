package main

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
	"github.com/kane/uchat/src/web"
)

const (
	defaultPort            = 34568
	defaultWebPort         = 8080
	pingMinimalInterval    = 25 * time.Second
	pingDefaultInterval    = 120 * time.Second
	webShutdownTimeout     = 5 * time.Second
	nameLength             = 16
)

type config struct {
	port         int
	peers        string
	pingInterval time.Duration
	webPort      int
	dbPath       string
	logLevel     string
	noWebServer  bool
	name         string
}

func main() {
	cfg := parseFlags()
	slog.SetDefault(log.NewLogger(os.Stderr, cfg.logLevel))
	slog.Info("application starting", "udp_port", cfg.port, "web_port", cfg.webPort, "name", cfg.name)

	if err := run(cfg); err != nil {
		slog.Error("application failed", "error", err)
		return
	}
	slog.Info("shutdown complete")
}

func run(cfg config) error {
	st, err := store.Open(cfg.dbPath)
	if err != nil {
		slog.Error("failed to open database", "error", err)
		return err
	}
	defer func() {
		if err := st.Close(); err != nil {
			slog.Error("failed to close database", "error", err)
		}
	}()

	srv, err := server.New(cfg.port, st, cfg.name)
	if err != nil {
		slog.Error("failed to start server", "error", err)
		return err
	}

	webServer, err := startWeb(cfg, srv, st)
	if err != nil {
		srv.Close()
		return err
	}
	defer shutdownWeb(webServer)

	connectPeers(srv, cfg.peers)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		srv.Serve()
	}()
	go func() {
		defer wg.Done()
		srv.StartPing(cfg.pingInterval)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	slog.Info("shutdown signal received, exiting...")
	// Close UDP connection and wait for both ping/serve goroutines to finish.
	srv.Close()
	wg.Wait()
	return nil
}

func startWeb(cfg config, srv *server.Server, st *store.Store) (*http.Server, error) {
	if cfg.noWebServer {
		return nil, nil
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.webPort))
	if err != nil {
		slog.Error("failed to listen on web port", "port", cfg.webPort, "error", err)
		return nil, err
	}
	webServer := web.New(fmt.Sprintf(":%d", cfg.webPort), srv, st, srv, cfg.name)
	go func() {
		if err := webServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			slog.Error("web server error", "error", err)
		}
	}()
	slog.Info("web server listening", "port", cfg.webPort)
	return webServer, nil
}

func shutdownWeb(webServer *http.Server) {
	if webServer == nil {
		slog.Info("web server was not started")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), webShutdownTimeout)
	defer cancel()
	if err := webServer.Shutdown(ctx); err != nil {
		slog.Error("web server shutdown error", "error", err)
		return
	}
	slog.Info("web server shut down")
}

func parseFlags() config {
	// Resolve the binary directory once so the --db help shows the real default.
	exePath, exeErr := os.Executable()
	exeDir := "."
	if exeErr == nil {
		exeDir = filepath.Dir(exePath)
	}
	defaultDb := filepath.Join(exeDir, fmt.Sprintf("uchat_%d.db", defaultPort))
	port := flag.Int("port", defaultPort, "UDP port to listen on")
	peers := flag.String("peers", "", "comma-separated peers (ip:port)")
	ping := flag.Duration("ping-interval", pingDefaultInterval,
		"interval between ping messages")
	webPort := flag.Int("web-port", defaultWebPort, "HTTP web server port")
	db := flag.String("db", "", fmt.Sprintf("SQLite database path (default: %s)", defaultDb))
	logLevel := flag.String("log-level", "info",
		"log level: debug, info, warn, error")
	noWebServer := flag.Bool("no-web-server", false, "disable web server")
	name := flag.String("name", "", "node name (default: random 16-char alphanumeric)")
	flag.Parse()
	// Ping interval: not given -> default (120s). Given and below the minimal delay -> clamp to minimal (25s).
	if *ping < pingMinimalInterval {
		*ping = pingMinimalInterval
	}
	// Resolve dbPath if not specified (port-specific, so each instance = 1 database)
	if *db == "" {
		if exeErr != nil {
			*db = fmt.Sprintf("uchat_%d.db", *port)
		} else {
			*db = filepath.Join(exeDir, fmt.Sprintf("uchat_%d.db", *port))
		}
	}
	// Generate random name if not provided
	if *name == "" {
		*name = generateRandomName(nameLength)
	}
	return config{
		port:         *port,
		peers:        *peers,
		pingInterval: *ping,
		webPort:      *webPort,
		dbPath:       *db,
		logLevel:     *logLevel,
		noWebServer:  *noWebServer,
		name:         *name,
	}
}

// generateRandomName creates a random alphanumeric string of the given length
// using crypto/rand for cryptographically secure randomness.
func generateRandomName(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	// Read more bytes than needed and map to charset
	numBytes := (length*len(charset) + 255) / 256
	raw := make([]byte, numBytes)
	if _, err := rand.Read(raw); err != nil {
		// Fallback: use deterministic charset cycling
		for i := range b {
			b[i] = charset[i%len(charset)]
		}
		return string(b)
	}
	for i := range b {
		b[i] = charset[raw[i]%byte(len(charset))]
	}
	return string(b)
}

func connectPeers(srv *server.Server, peers string) {
	for _, p := range strings.Fields(strings.ReplaceAll(peers, ",", " ")) {
		if err := srv.Connect(p); err != nil {
			slog.Error("failed to connect to peer", "peer", p, "error", err)
		}
	}
}