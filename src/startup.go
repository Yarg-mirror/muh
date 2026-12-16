package main

import (
	"fmt"
	"net/http"

	"github.com/Yarg-mirror/muh/src/config"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/upnp"
	"github.com/Yarg-mirror/muh/src/web"
)

func run(cfg config.Config, logStore *log.Store) error {
	finalized, err := cfg.Finalize()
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

func serveNode(cfg config.Config, messageStore *store.Store, nodeIdentity *identity.Identity, logStore *log.Store, broker *web.Broker) error {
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
func initNodeServices(cfg config.Config) (*store.Store, *web.Broker, *identity.Identity, error) {
	messageStore, broker, err := initStoreAndBroker(cfg.DBPath)
	if err != nil {
		return nil, nil, nil, err
	}
	nodeIdentity, err := nodeTransportIdentity(cfg)
	if err != nil {
		broker.Close()
		messageStore.Close()
		return nil, nil, nil, err
	}
	return messageStore, broker, nodeIdentity, nil
}

// startNodeServices creates the UDP server, sets up its endpoint, and
// starts services, closing any UPnP mapping already created on failure.
func startNodeServices(cfg config.Config, messageStore *store.Store, nodeIdentity *identity.Identity, logStore *log.Store, broker *web.Broker) (*mesh.Server, *upnp.Mapping, *http.Server, error) {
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
// Headless keeps a durable transport key; web modes use an ephemeral
// transport identity (the durable user identity lives in the store).
func loadNodeIdentity(dbPath string) (*identity.Identity, error) {
	if dbPath == ":memory:" {
		return ephemeralNodeIdentity()
	}
	nodeIdentity, err := identity.LoadOrCreate(dbPath)
	if err != nil {
		return nil, fmt.Errorf("load node identity: %w", err)
	}
	return nodeIdentity, nil
}

// ephemeralNodeIdentity generates a fresh mesh transport identity.
func ephemeralNodeIdentity() (*identity.Identity, error) {
	nodeIdentity, err := identity.Generate()
	if err != nil {
		return nil, fmt.Errorf("generate node identity: %w", err)
	}
	return nodeIdentity, nil
}

// nodeTransportIdentity returns the transport identity for cfg: headless
// keeps a durable file key, web modes use an ephemeral identity.
func nodeTransportIdentity(cfg config.Config) (*identity.Identity, error) {
	if cfg.Mode == config.WebModeHeadless {
		return loadNodeIdentity(cfg.DBPath)
	}
	return ephemeralNodeIdentity()
}
