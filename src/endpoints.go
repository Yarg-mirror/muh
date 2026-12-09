package main

import (
	"fmt"
	"net"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
	"github.com/kane/uchat/src/upnp"
)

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
	mapping, err := upnp.MapUDP(localPort, cfg.upnpExternalPort, upnp.DefaultTimeout)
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
