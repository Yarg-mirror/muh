package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"net"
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
	"github.com/kane/uchat/src/upnp"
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
	port             int
	bootstrap        string
	pingInterval     time.Duration
	webPort          int
	dbPath           string
	logLevel         string
	apiOnly          bool
	headless         bool
	name             string
	advertise        string
	stun             string
	upnpEnabled      bool
	upnpExternalPort int
}

func main() {
	cfg := parseFlags()
	logStore := log.NewStore(log.HistorySize)
	log.SetDefault(log.NewLoggerWithStore(os.Stderr, logStore, cfg.logLevel))
	log.Debug("parsed config", "bootstrap", cfg.bootstrap, "name", cfg.name, "port", cfg.port)
	log.Info("application starting", "udp_port", cfg.port,
		"web_port", cfg.webPort, "api_only", cfg.apiOnly,
		"headless", cfg.headless, "name", cfg.name)

	if err := run(cfg, logStore); err != nil {
		log.Error("application failed", "error", err)
		os.Exit(1)
	}
	log.Info("shutdown complete")
}

func run(cfg config, logStore *log.Store) error {
	if cfg.headless && cfg.apiOnly {
		return fmt.Errorf("-headless and -api-only are mutually exclusive")
	}
	if cfg.upnpExternalPort < 0 || cfg.upnpExternalPort > 65535 {
		return fmt.Errorf("invalid UPnP external port %d", cfg.upnpExternalPort)
	}
	if err := server.ValidateName(cfg.name); err != nil {
		return fmt.Errorf("invalid node name: %w", err)
	}

	st, err := store.Open(cfg.dbPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	broker := web.NewBroker()
	defer broker.Close()

	mode := server.ModeNode
	if cfg.headless {
		mode = server.ModeHeadless
	}
	srv, err := server.New(cfg.port, st, cfg.name, mode)
	if err != nil {
		return fmt.Errorf("create server: %w", err)
	}
	defer srv.Close()
	endpointSet := false
	if cfg.advertise != "" {
		if err := srv.SetAdvertise(cfg.advertise); err != nil {
			return fmt.Errorf("invalid advertise endpoint: %w", err)
		}
		endpointSet = true
	}
	if !endpointSet && cfg.upnpEnabled {
		localPort := srv.Conn.LocalAddr().(*net.UDPAddr).Port
		mapping, err := upnp.MapUDP(localPort, cfg.upnpExternalPort,
			2*time.Second)
		if err != nil {
			log.Warn("UPnP mapping unavailable", "error", err)
		} else if err := srv.SetAdvertise(mapping.ExternalEndpoint()); err != nil {
			log.Warn("UPnP endpoint rejected",
				"endpoint", mapping.ExternalEndpoint(), "error", err)
			_ = mapping.Close()
		} else {
			endpointSet = true
			log.Info("UPnP mapping active", "endpoint", mapping.ExternalEndpoint())
			defer func() {
				if err := mapping.Close(); err != nil {
					log.Warn("UPnP mapping cleanup failed", "error", err)
				}
			}()
		}
	}
	if !endpointSet && cfg.stun != "" {
		if err := srv.DiscoverEndpoint(cfg.stun); err != nil {
			log.Warn("endpoint discovery failed", "observer", cfg.stun,
				"error", err)
		}
	}

	var webServer *http.Server
	if !cfg.headless {
		srv.SetEventSink(broker)
		logStore.SetObserver(func(record json.RawMessage) {
			broker.Publish(web.Event{Type: server.EventLog, Data: record})
		})
		webServer = startWeb(cfg, srv, st, logStore, broker)
	}

	srv.StartPing(cfg.pingInterval)
	connectBootstrap(srv, cfg.bootstrap)

	go srv.Serve()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-ctx.Done()

	log.Info("shutting down")
	if webServer != nil {
		shutdownWeb(webServer)
	}
	return nil
}

func startWeb(cfg config, srv *server.Server, st *store.Store, logs *log.Store, broker *web.Broker) *http.Server {
	ws := web.New(fmt.Sprintf(":%d", cfg.webPort), srv, st, srv, logs, broker, cfg.name, cfg.apiOnly)
	ws.RegisterOnShutdown(broker.Close)
	go func() {
		if err := ws.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("web server error", "error", err)
		}
	}()
	return ws
}

func shutdownWeb(webServer *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), webShutdownTimeout)
	defer cancel()
	if err := webServer.Shutdown(ctx); err != nil {
		log.Error("web server shutdown error", "error", err)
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
	bootstrap := flag.String("bootstrap", "",
		"comma-separated bootstrap peers (ip:port)")
	ping := flag.Duration("ping-interval", pingDefaultInterval,
		"interval between ping messages")
	webPort := flag.Int("web-port", defaultWebPort, "HTTP web server port")
	db := flag.String("db", "", fmt.Sprintf("SQLite database path (default: %s)", defaultDb))
	logLevel := flag.String("log-level", "info",
		"log level: debug, info, warn, error")
	apiOnly := flag.Bool("api-only", false, "serve only the API, without the web UI")
	headless := flag.Bool("headless", false, "UDP-only mode: disable the HTTP server")
	name := flag.String("name", "", "node name (default: random 16-char alphanumeric)")
	advertise := flag.String("advertise", "", "public UDP endpoint to advertise (ip:port)")
	stun := flag.String("stun", "", "uchat observer for endpoint discovery (ip:port)")
	upnpEnabled := flag.Bool("upnp", true, "try UPnP UDP port mapping")
	upnpExternalPort := flag.Int("upnp-external-port", 0,
		"UPnP external UDP port (0 = local port)")
	flag.Parse()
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
		port:             *port,
		bootstrap:        *bootstrap,
		pingInterval:     *ping,
		webPort:          *webPort,
		dbPath:           *db,
		logLevel:         *logLevel,
		apiOnly:          *apiOnly,
		headless:         *headless,
		name:             *name,
		advertise:        *advertise,
		stun:             *stun,
		upnpEnabled:      *upnpEnabled,
		upnpExternalPort: *upnpExternalPort,
	}
}

func generateRandomName(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	raw := make([]byte, length)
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

func connectBootstrap(srv *server.Server, bootstrap string) {
	for _, p := range strings.Fields(strings.ReplaceAll(bootstrap, ",", " ")) {
		if err := srv.Connect(p); err != nil {
			log.Error("failed to connect to peer", "peer", p, "error", err)
		}
	}
}
