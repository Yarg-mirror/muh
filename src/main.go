package main

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
	"github.com/kane/uchat/src/web"
)

const (
	defaultPort         = 34568
	defaultWebPort      = 8080
	pingMinimalInterval = 25 * time.Second
	pingDefaultInterval = 120 * time.Second
	webShutdownTimeout  = 5 * time.Second
	nameLength          = 16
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
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	srv, err := server.New(cfg.port, st, cfg.name)
	if err != nil {
		return fmt.Errorf("create server: %w", err)
	}
	defer srv.Close()

	webServer, err := startWeb(cfg, srv, st, cfg.name)
	if err != nil {
		return fmt.Errorf("start web server: %w", err)
	}

	srv.StartPing(cfg.pingInterval)
	connectPeers(srv, cfg.peers)

	go srv.Serve()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-ctx.Done()

	slog.Info("shutting down")
	shutdownWeb(webServer)
	return nil
}

func startWeb(cfg config, srv *server.Server, st *store.Store, name string) (*http.Server, error) {
	ws := web.New(fmt.Sprintf(":%d", cfg.webPort), srv, st, srv, name)
	go func() {
		if err := ws.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("web server error", "error", err)
		}
	}()
	return ws, nil
}

func shutdownWeb(webServer *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), webShutdownTimeout)
	defer cancel()
	if err := webServer.Shutdown(ctx); err != nil {
		slog.Error("web server shutdown error", "error", err)
	}
}

func parseFlags() config {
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
	slog.Debug("parsed config", "peers", *peers, "name", *name, "port", *port)
	if *ping < pingMinimalInterval {
		*ping = pingMinimalInterval
	}
	if *db == "" {
		if exeErr != nil {
			*db = fmt.Sprintf("uchat_%d.db", *port)
		} else {
			*db = filepath.Join(exeDir, fmt.Sprintf("uchat_%d.db", *port))
		}
	}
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

func generateRandomName(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	numBytes := length
	raw := make([]byte, numBytes)
	if _, err := rand.Read(raw); err != nil {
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
