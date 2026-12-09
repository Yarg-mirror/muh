package main

import (
	"fmt"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/web"
)

// run executes the application lifecycle: validation, store/broker init,
// UDP server creation, endpoint setup, service startup, and shutdown wait.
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

	udpServer, mapping, err := initUDPEndpoints(cfg, messageStore)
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
