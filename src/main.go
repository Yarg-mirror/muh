package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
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
	defaultPort          = 34568
	defaultWebPort       = 8080
	pingMinimalInterval  = 25 * time.Second
	pingDefaultInterval  = 120 * time.Second
)

type config struct {
	port          int
	peers         string
	pingInterval  time.Duration
	webPort       int
	dbPath        string
	logLevel      string
	noWebServer   bool
}

func main() {
	cfg := parseFlags()
	slog.SetDefault(newLogger(os.Stderr, cfg.logLevel))
	slog.Info("application starting", "udp_port", cfg.port, "web_port", cfg.webPort)

	st, err := store.Open(cfg.dbPath)
	if err != nil {
		slog.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	srv, err := server.New(cfg.port, st)
	if err != nil {
		slog.Error("failed to start server", "error", err)
		os.Exit(1)
	}

	var webServer *http.Server
	if !cfg.noWebServer {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.webPort))
		if err != nil {
			slog.Error("failed to listen on web port",
				"port", cfg.webPort, "error", err)
			os.Exit(1)
		}
		webServer = web.New(fmt.Sprintf(":%d", cfg.webPort), srv, st, srv)
		go func() {
			if err := webServer.Serve(ln); err != nil && err != http.ErrServerClosed {
				slog.Error("web server error", "error", err)
			}
		}()
		slog.Info("web server listening", "port", cfg.webPort)
	}

	connectPeers(srv, cfg.peers)
	go srv.Serve()
	go srv.StartPing(cfg.pingInterval)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	slog.Info("shutdown signal received, exiting...")

	shutdownWeb(webServer)
	srv.Close()
	slog.Info("shutdown complete")
}

func shutdownWeb(webServer *http.Server) {
	if webServer == nil {
		slog.Info("web server was not started")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := webServer.Shutdown(ctx); err != nil {
		slog.Error("web server shutdown error", "error", err)
		return
	}
	slog.Info("web server shut down")
}

func parseFlags() config {
	port := flag.Int("port", defaultPort, "UDP port to listen on")
	peers := flag.String("peers", "", "comma-separated peers (ip:port)")
	ping := flag.Duration("ping-interval", pingDefaultInterval,
		"interval between ping messages")
	webPort := flag.Int("web-port", defaultWebPort, "HTTP web server port")
	db := flag.String("db", "", "SQLite database path (default: uchat_<port>.db)")
	logLevel := flag.String("log-level", "info",
		"log level: debug, info, warn, error")
	noWebServer := flag.Bool("no-web-server", false, "disable web server")
	flag.Parse()
	// Clamp ping interval: negative → minimal
	if *ping < pingMinimalInterval {
		*ping = pingMinimalInterval
	}
	// Resolve dbPath if not specified (port-specific, so each instance = 1 database)
	if *db == "" {
		*db = fmt.Sprintf("uchat_%d.db", *port)
	}
	return config{
		port:         *port,
		peers:        *peers,
		pingInterval: *ping,
		webPort:      *webPort,
		dbPath:       *db,
		logLevel:     *logLevel,
		noWebServer:  *noWebServer,
	}
}

func connectPeers(srv *server.Server, peers string) {
	for _, p := range strings.Fields(strings.ReplaceAll(peers, ",", " ")) {
		if err := srv.Connect(p); err != nil {
			slog.Error("failed to connect to peer", "peer", p, "error", err)
		}
	}
}

func newLogger(w io.Writer, level string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{
		Level: lvl,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey {
				if l, ok := a.Value.Any().(slog.Level); ok {
					a.Value = slog.StringValue(levelName(l))
				}
			}
			return a
		},
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "ERROR"
	case l >= slog.LevelWarn:
		return "WARN"
	case l >= slog.LevelInfo:
		return "INFO"
	default:
		return "DEBUG"
	}
}
