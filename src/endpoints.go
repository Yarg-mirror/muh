package main

import (
	"fmt"
	"net"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/upnp"
)

// initUDPEndpoints creates the UDP server and sets up the public endpoint.
func initUDPEndpoints(cfg config, messageStore *store.Store, nodeIdentity *identity.Identity) (*server.Server, *upnp.Mapping, error) {
	mode := server.ModeNode
	if cfg.headless {
		mode = server.ModeHeadless
	}
	udpServer, err := server.New(cfg.port, messageStore, cfg.name, mode)
	if err != nil {
		return nil, nil, fmt.Errorf("create server: %w", err)
	}
	udpServer.SetIdentity(nodeIdentity)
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
	if err := tryAdvertise(udpServer, cfg); err != nil {
		return nil, err
	}
	mapping, err := tryUPnP(udpServer, cfg)
	if mapping != nil || err != nil {
		return mapping, err
	}
	trySTUN(udpServer, cfg)
	return nil, nil
}

// tryAdvertise sets the advertised endpoint from -advertise flag.
func tryAdvertise(udpServer *server.Server, cfg config) error {
	if cfg.advertise == "" {
		return nil
	}
	if err := udpServer.SetAdvertise(cfg.advertise); err != nil {
		return fmt.Errorf("invalid advertise endpoint: %w", err)
	}
	return nil
}

// tryUPnP attempts to create a UPnP port mapping.
func tryUPnP(udpServer *server.Server, cfg config) (*upnp.Mapping, error) {
	if !cfg.upnpEnabled {
		return nil, nil
	}
	localAddr, ok := udpServer.Conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		log.Warn("UPnP mapping unavailable", "error", fmt.Errorf("unexpected local address type %T", udpServer.Conn.LocalAddr()))
		return nil, nil
	}
	mapping, err := upnp.MapUDP(localAddr.Port, cfg.upnpExternalPort, upnp.DefaultTimeout)
	if err != nil {
		log.Warn("UPnP mapping unavailable", "error", err)
		return nil, nil
	}
	if !advertiseUPnPMapping(udpServer, mapping) {
		return nil, nil
	}
	log.Info("UPnP mapping active", "endpoint", mapping.ExternalEndpoint())
	return mapping, nil
}

// advertiseUPnPMapping publishes the mapping endpoint on the server,
// closing the mapping when the endpoint is rejected. It reports
// whether the endpoint was accepted.
func advertiseUPnPMapping(udpServer *server.Server, mapping *upnp.Mapping) bool {
	if err := udpServer.SetAdvertise(mapping.ExternalEndpoint()); err != nil {
		log.Warn("UPnP endpoint rejected",
			"endpoint", mapping.ExternalEndpoint(), "error", err)
		if err := mapping.Close(); err != nil {
			log.Warn("failed to close UPnP mapping", "error", err)
		}
		return false
	}
	return true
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
