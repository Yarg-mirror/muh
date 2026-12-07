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
	if cfg.headless && cfg.apiOnly {
		return fmt.Errorf("-headless and -api-only are mutually exclusive")
	}
	if cfg.upnpExternalPort < 0 || cfg.upnpExternalPort > 65535 {
		return fmt.Errorf("invalid UPnP external port %d", cfg.upnpExternalPort)
	}
	if err := server.ValidateName(cfg.name); err != nil {
		return fmt.Errorf("invalid node name: %w", err)
	}

	messageStore, err := store.Open(cfg.dbPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer messageStore.Close()

	broker := web.NewBroker()
	defer broker.Close()

	mode := server.ModeNode
	if cfg.headless {
		mode = server.ModeHeadless
	}
	udpServer, err := server.New(cfg.port, messageStore, cfg.name, mode)
	if err != nil {
		return fmt.Errorf("create server: %w", err)
	}
	defer udpServer.Close()
	mapping, err := setupEndpoint(udpServer, cfg)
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

	var webServer *http.Server
	if !cfg.headless {
		webServer, err = startWebServer(cfg, udpServer, messageStore, logStore, broker)
		if err != nil {
			return fmt.Errorf("start web server: %w", err)
		}
	}

	udpServer.StartPing(cfg.pingInterval)
	connectBootstrap(udpServer, cfg.bootstrap)

	go udpServer.Serve()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-ctx.Done()

	log.Info("shutting down")
	if webServer != nil {
		shutdownWeb(webServer)
	}
	return nil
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

func setupEndpoint(udpServer *server.Server, cfg config) (*upnp.Mapping, error) {
	if cfg.advertise != "" {
		if err := udpServer.SetAdvertise(cfg.advertise); err != nil {
			return nil, fmt.Errorf("invalid advertise endpoint: %w", err)
		}
		return nil, nil
	}
	if cfg.upnpEnabled {
		localPort := udpServer.Conn.LocalAddr().(*net.UDPAddr).Port
		mapping, err := upnp.MapUDP(localPort, cfg.upnpExternalPort,
			2*time.Second)
		if err != nil {
			log.Warn("UPnP mapping unavailable", "error", err)
		} else if err := udpServer.SetAdvertise(mapping.ExternalEndpoint()); err != nil {
			log.Warn("UPnP endpoint rejected",
				"endpoint", mapping.ExternalEndpoint(), "error", err)
			_ = mapping.Close()
		} else {
			log.Info("UPnP mapping active", "endpoint", mapping.ExternalEndpoint())
			return mapping, nil
		}
	}
	if cfg.stun != "" {
		if err := udpServer.DiscoverEndpoint(cfg.stun); err != nil {
			log.Warn("endpoint discovery failed", "observer", cfg.stun,
				"error", err)
		}
	}
	return nil, nil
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
