package main

import (
	"fmt"
	"net/http"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/upnp"
	"github.com/Yarg-mirror/muh/src/web"
)

func run(cfg config, logStore *log.Store) error {
	exeDir, exeOK := executableDir()
	finalized, err := finalizeConfig(cfg, exeDir, exeOK)
	if err != nil {
		return err
	}
	cfg = finalized
	messageStore, broker, nodeIdentity, err := initNodeServices(cfg)
	if err != nil {
		return err
	}
	defer messageStore.Close()
	defer broker.Close()
	return serveNode(cfg, messageStore, nodeIdentity, logStore, broker)
}

func serveNode(cfg config, messageStore *store.Store, nodeIdentity *identity.Identity, logStore *log.Store, broker *web.Broker) error {
	udpServer, mapping, webServer, err := startNodeServices(cfg, messageStore, nodeIdentity, logStore, broker)
	if err != nil {
		return err
	}
	defer closeUPnPMapping(mapping)
	if mapping != nil {
		watchdog := startEndpointWatchdog(mapping)
		defer watchdog.stop() // LIFO: stops before the mapping closes
	}
	waitForShutdown(webServer, udpServer)
	return nil
}

// initNodeServices opens store/broker and loads the node identity.
// On identity failure it closes both, mirroring run's defers.
func initNodeServices(cfg config) (*store.Store, *web.Broker, *identity.Identity, error) {
	messageStore, broker, err := initStoreAndBroker(cfg.dbPath)
	if err != nil {
		return nil, nil, nil, err
	}
	nodeIdentity, err := loadNodeIdentity(cfg.dbPath)
	if err != nil {
		broker.Close()
		messageStore.Close()
		return nil, nil, nil, err
	}
	return messageStore, broker, nodeIdentity, nil
}

// startNodeServices creates the UDP server, sets up its endpoint, and
// starts services, closing any UPnP mapping already created on failure.
func startNodeServices(cfg config, messageStore *store.Store, nodeIdentity *identity.Identity, logStore *log.Store, broker *web.Broker) (*mesh.Server, *upnp.Mapping, *http.Server, error) {
	udpServer, mapping, err := initUDPEndpoints(cfg, messageStore, nodeIdentity)
	if err != nil {
		return nil, nil, nil, err
	}
	webServer, err := startServices(cfg, udpServer, messageStore, logStore, broker)
	if err != nil {
		closeUPnPMapping(mapping)
		return nil, nil, nil, err
	}
	return udpServer, mapping, webServer, nil
}

// closeUPnPMapping closes a UPnP mapping, logging any failure. A nil
// mapping is a no-op.
func closeUPnPMapping(mapping *upnp.Mapping) {
	if mapping == nil {
		return
	}
	if err := mapping.Close(); err != nil {
		log.Warn("UPnP mapping cleanup failed", "error", err)
	}
}

func validateConfig(cfg config) error {
	if portOutOfRange(cfg.port) {
		return fmt.Errorf("invalid UDP port %d", cfg.port)
	}
	if portOutOfRange(cfg.webPort) {
		return fmt.Errorf("invalid web port %d", cfg.webPort)
	}
	if cfg.upnpExternalPort < 0 || cfg.upnpExternalPort > maxUDPPort {
		return fmt.Errorf("invalid UPnP external port %d", cfg.upnpExternalPort)
	}
	if err := mesh.ValidateName(cfg.name); err != nil {
		return fmt.Errorf("invalid node name: %w", err)
	}
	if !log.ValidLevelName(cfg.logLevel) {
		return fmt.Errorf("invalid log level %q", cfg.logLevel)
	}
	return nil
}

func initStoreAndBroker(dbPath string) (*store.Store, *web.Broker, error) {
	messageStore, err := store.Open(dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open store: %w", err)
	}
	broker := web.NewBroker()
	return messageStore, broker, nil
}

// loadNodeIdentity loads the durable key pair beside the DB (binary dir
// by default); an in-memory DB gets a fresh ephemeral identity.
func loadNodeIdentity(dbPath string) (*identity.Identity, error) {
	if dbPath == ":memory:" {
		id, err := identity.Generate()
		if err != nil {
			return nil, fmt.Errorf("generate node identity: %w", err)
		}
		return id, nil
	}
	id, err := identity.LoadOrCreate(dbPath)
	if err != nil {
		return nil, fmt.Errorf("load node identity: %w", err)
	}
	return id, nil
}
