package main

import (
	"fmt"
	"net"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/upnp"
)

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
	if !cfg.headless {
		udpServer.SetContactStore(messageStore)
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

func tryAdvertise(udpServer *server.Server, cfg config) error {
	if cfg.advertise == "" {
		return nil
	}
	if err := udpServer.SetAdvertise(cfg.advertise); err != nil {
		return fmt.Errorf("invalid advertise endpoint: %w", err)
	}
	return nil
}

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
// closing it when rejected. Reports whether accepted.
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

func trySTUN(udpServer *server.Server, cfg config) {
	if cfg.stun == "" {
		return
	}
	if err := udpServer.DiscoverEndpoint(cfg.stun); err != nil {
		log.Warn("endpoint discovery failed", "observer", cfg.stun, "error", err)
	}
}

// endpointRefreshInterval is the UPnP mapping refresh cadence: a
// gateway reboot or dropped mapping is healed within one interval,
// and an external address change is logged within one interval.
const endpointRefreshInterval = 10 * time.Minute

// endpointWatchdog refreshes a UPnP mapping on a timer until stopped.
type endpointWatchdog struct {
	stopRequested chan struct{}
	stopped       chan struct{}
}

// startEndpointWatchdog starts refreshing mapping every
// endpointRefreshInterval. Stop must be called before closing the
// mapping so no refresh races the close.
func startEndpointWatchdog(mapping *upnp.Mapping) *endpointWatchdog {
	watchdog := &endpointWatchdog{
		stopRequested: make(chan struct{}),
		stopped:       make(chan struct{}),
	}
	go watchdog.loop(mapping)
	return watchdog
}

func (watchdog *endpointWatchdog) loop(mapping *upnp.Mapping) {
	defer close(watchdog.stopped)
	ticker := time.NewTicker(endpointRefreshInterval)
	defer ticker.Stop()
	previousEndpoint := mapping.ExternalEndpoint()
	for {
		select {
		case <-watchdog.stopRequested:
			return
		case <-ticker.C:
			previousEndpoint = endpointRefreshTick(previousEndpoint, mapping.Refresh)
		}
	}
}

// stop signals the loop to exit and waits for it.
func (watchdog *endpointWatchdog) stop() {
	close(watchdog.stopRequested)
	<-watchdog.stopped
}

// endpointRefreshTick runs one refresh cycle: it calls refresh, logs
// failures and endpoint changes, and returns the endpoint to track
// next — the refreshed one on success, previous on failure. The
// advertised endpoint is never changed here: on divergence the
// operator must restart with -advertise, since a hot-swap would
// break the fingerprints of live peers.
func endpointRefreshTick(previous string, refresh func() (string, error)) string {
	current, err := refresh()
	if err != nil {
		log.Warn("UPnP mapping refresh failed", "error", err,
			"endpoint", previous)
		return previous
	}
	if current != previous {
		log.Warn("UPnP endpoint changed, restart with -advertise",
			"previous", previous, "current", current)
	} else {
		log.Debug("UPnP mapping refreshed", "endpoint", current)
	}
	return current
}
