package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
	"github.com/kane/uchat/src/upnp"
	"github.com/kane/uchat/src/web"
)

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
	if err := validateConfig(cfg); err != nil {
		return err
	}

	messageStore, broker, err := initStoreAndBroker(cfg.dbPath)
	if err != nil {
		return err
	}
	defer messageStore.Close()
	defer broker.Close()

	udpServer, mapping, err := initUDPEndpoints(cfg, messageStore, logStore)
	if err != nil {
		return err
	}
	if mapping != nil {
		defer func() {
			if err := mapping.Close(); err != nil {
				log.Warn("UPnP mapping cleanup failed", "error", err)
			}
		}()
	}

	webServer, err := startServices(cfg, udpServer, messageStore, logStore, broker)
	if err != nil {
		return err
	}

	waitForShutdown(webServer, udpServer)
	return nil
}

// validateConfig checks the configuration for validity.
func validateConfig(cfg config) error {
	if cfg.headless && cfg.apiOnly {
		return fmt.Errorf("-headless and -api-only are mutually exclusive")
	}
	if cfg.upnpExternalPort < 0 || cfg.upnpExternalPort > 65535 {
		return fmt.Errorf("invalid UPnP external port %d", cfg.upnpExternalPort)
	}
	if err := server.ValidateName(cfg.name); err != nil {
		return fmt.Errorf("invalid node name: %w", err)
	}
	return nil
}

// initStoreAndBroker opens the message store and creates the event broker.
func initStoreAndBroker(dbPath string) (*store.Store, *web.Broker, error) {
	messageStore, err := store.Open(dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open store: %w", err)
	}
	broker := web.NewBroker()
	return messageStore, broker, nil
}

// initUDPEndpoints creates the UDP server and sets up the public endpoint.
func initUDPEndpoints(cfg config, messageStore *store.Store, logStore *log.Store) (*server.Server, *upnp.Mapping, error) {
	mode := server.ModeNode
	if cfg.headless {
		mode = server.ModeHeadless
	}
	udpServer, err := server.New(cfg.port, messageStore, cfg.name, mode)
	if err != nil {
		return nil, nil, fmt.Errorf("create server: %w", err)
	}
	mapping, err := setupEndpoint(udpServer, cfg)
	if err != nil {
		udpServer.Close()
		return nil, nil, err
	}
	return udpServer, mapping, nil
}

// startServices starts the ping loop, bootstrap connections, and web server.
func startServices(cfg config, udpServer *server.Server, messageStore *store.Store, logStore *log.Store, broker *web.Broker) (*http.Server, error) {
	udpServer.StartPing(cfg.pingInterval)
	connectBootstrap(udpServer, cfg.bootstrap)

	go udpServer.Serve()

	var webServer *http.Server
	if !cfg.headless {
		var err error
		webServer, err = startWebServer(cfg, udpServer, messageStore, logStore, broker)
		if err != nil {
			return nil, fmt.Errorf("start web server: %w", err)
		}
	}
	return webServer, nil
}

// waitForShutdown blocks until signal and then shuts down the web server.
func waitForShutdown(webServer *http.Server, udpServer *server.Server) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-ctx.Done()

	log.Info("shutting down")
	if webServer != nil {
		shutdownWeb(webServer)
	}
	_ = udpServer // silence unused warning if needed
}

func startWebServer(cfg config, udpServer *server.Server, messageStore *store.Store,
	logStore *log.Store, broker *web.Broker) (*http.Server, error) {
	udpServer.SetEventSink(broker)
	logStore.SetObserver(func(record json.RawMessage) {
		broker.Publish(web.Event{Type: server.EventLog, Data: record})
	})
	addr := net.JoinHostPort(cfg.webAddr, strconv.Itoa(cfg.webPort))
	return web.Start(addr, udpServer, messageStore,
		udpServer, logStore, broker, cfg.name, cfg.apiOnly)
}

// setupEndpoint configures the public endpoint using priority:
// -advertise > UPnP > -stun > local.
func setupEndpoint(udpServer *server.Server, cfg config) (*upnp.Mapping, error) {
	if mapping, err := tryAdvertise(udpServer, cfg); mapping != nil || err != nil {
		return mapping, err
	}
	if mapping, err := tryUPnP(udpServer, cfg); mapping != nil || err != nil {
		return mapping, err
	}
	trySTUN(udpServer, cfg)
	return nil, nil
}

// tryAdvertise sets the advertised endpoint from -advertise flag.
func tryAdvertise(udpServer *server.Server, cfg config) (*upnp.Mapping, error) {
	if cfg.advertise == "" {
		return nil, nil
	}
	if err := udpServer.SetAdvertise(cfg.advertise); err != nil {
		return nil, fmt.Errorf("invalid advertise endpoint: %w", err)
	}
	return nil, nil
}

// tryUPnP attempts to create a UPnP port mapping.
func tryUPnP(udpServer *server.Server, cfg config) (*upnp.Mapping, error) {
	if !cfg.upnpEnabled {
		return nil, nil
	}
	localPort := udpServer.Conn.LocalAddr().(*net.UDPAddr).Port
	mapping, err := upnp.MapUDP(localPort, cfg.upnpExternalPort, 2*time.Second)
	if err != nil {
		log.Warn("UPnP mapping unavailable", "error", err)
		return nil, nil
	}
	if err := udpServer.SetAdvertise(mapping.ExternalEndpoint()); err != nil {
		log.Warn("UPnP endpoint rejected",
			"endpoint", mapping.ExternalEndpoint(), "error", err)
		_ = mapping.Close()
		return nil, nil
	}
	log.Info("UPnP mapping active", "endpoint", mapping.ExternalEndpoint())
	return mapping, nil
}

// trySTUN attempts endpoint discovery via a uchat observer.
func trySTUN(udpServer *server.Server, cfg config) {
	if cfg.stun == "" {
		return
	}
	if err := udpServer.DiscoverEndpoint(cfg.stun); err != nil {
		log.Warn("endpoint discovery failed", "observer", cfg.stun, "error", err)
	}
}

func shutdownWeb(webServer *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), webShutdownTimeout)
	defer cancel()
	if err := webServer.Shutdown(ctx); err != nil {
		log.Error("web server shutdown error", "error", err)
	}
}

func connectBootstrap(udpServer *server.Server, bootstrap string) {
	for _, bootstrapPeer := range strings.Fields(strings.ReplaceAll(bootstrap, ",", " ")) {
		if err := udpServer.Connect(bootstrapPeer); err != nil {
			log.Error("failed to connect to peer", "peer", bootstrapPeer, "error", err)
		}
	}
}
