package main

import (
	"fmt"
	"net/http"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/upnp"
	"github.com/Yarg-mirror/muh/src/web"
)

// run executes the application lifecycle: validation, store/broker init,
// UDP server creation, endpoint setup, service startup, and shutdown wait.
func run(cfg config, logStore *log.Store) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	messageStore, broker, nodeIdentity, err := initNodeServices(cfg)
	if err != nil {
		return err
	}
	defer messageStore.Close()
	defer broker.Close()
	udpServer, mapping, webServer, err := startNodeServices(cfg, messageStore, nodeIdentity, logStore, broker)
	if err != nil {
		return err
	}
	defer closeUPnPMapping(mapping)
	waitForShutdown(webServer, udpServer)
	return nil
}

// initNodeServices opens the store and broker and loads the node
// identity, closing store then broker again if identity loading
// fails (the cleanup run defers would have performed).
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

// startNodeServices creates the UDP server, sets up its public
// endpoint, and starts the services. A startup failure closes any
// UPnP mapping already created.
func startNodeServices(cfg config, messageStore *store.Store, nodeIdentity *identity.Identity, logStore *log.Store, broker *web.Broker) (*server.Server, *upnp.Mapping, *http.Server, error) {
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

// validateConfig checks the configuration for validity.
func validateConfig(cfg config) error {
	if cfg.headless && cfg.apiOnly {
		return fmt.Errorf("-headless and -api-only are mutually exclusive")
	}
	if cfg.upnpExternalPort < 0 || cfg.upnpExternalPort > maxUDPPort {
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

// loadNodeIdentity charge la paire de clés du nœud depuis la base dbPath :
// dbPath.key et dbPath.pub vivent donc dans le même dossier que la DB
// (le dossier du binaire par défaut). Une DB en mémoire ne peut rien
// persister : l'identité est alors éphémère, régénérée à chaque démarrage.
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
