package main

import (
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/Yarg-mirror/muh/src/config"
	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/upnp"
)

func initUDPEndpoints(cfg config.Config, messageStore *store.Store, nodeIdentity *identity.Identity) (*mesh.Server, *upnp.Mapping, error) {
	mode := mesh.ModeNode
	if cfg.Mode == config.WebModeHeadless {
		mode = mesh.ModeHeadless
	}
	udpServer, err := mesh.New(cfg.Port, cfg.Name, mode)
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

// setupEndpoint configures the public endpoint: UPnP when enabled,
// otherwise the endpoint is auto-learned from observed HELLO_ACK/PONG.
func setupEndpoint(udpServer *mesh.Server, cfg config.Config) (*upnp.Mapping, error) {
	return tryUPnP(udpServer, cfg)
}

func tryUPnP(udpServer *mesh.Server, cfg config.Config) (*upnp.Mapping, error) {
	if !cfg.UPnPEnabled {
		return nil, nil
	}
	localAddr, ok := udpServer.Conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		log.Warn("UPnP mapping unavailable", "error", fmt.Errorf("unexpected local address type %T", udpServer.Conn.LocalAddr()))
		return nil, nil
	}
	mapping, err := upnp.MapUDP(localAddr.Port, cfg.UPnPExternalPort, upnp.DefaultTimeout)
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
func advertiseUPnPMapping(udpServer *mesh.Server, mapping *upnp.Mapping) bool {
	if err := udpServer.SetLockedAdvertise(mapping.ExternalEndpoint().String()); err != nil {
		log.Warn("UPnP endpoint rejected",
			"endpoint", mapping.ExternalEndpoint(), "error", err)
		if err := mapping.Close(); err != nil {
			log.Warn("failed to close UPnP mapping", "error", err)
		}
		return false
	}
	return true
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
// advertised endpoint is never changed here (locked UPnP endpoint):
// a divergence is logged only, since a hot-swap would break the
// fingerprints of live peers.
func endpointRefreshTick(previous netip.AddrPort, refresh func() (netip.AddrPort, error)) netip.AddrPort {
	current, err := refresh()
	if err != nil {
		log.Warn("UPnP mapping refresh failed", "error", err,
			"endpoint", previous)
		return previous
	}
	if current != previous {
		log.Warn("UPnP endpoint changed, advertised endpoint unchanged",
			"previous", previous, "current", current)
	} else {
		log.Debug("UPnP mapping refreshed", "endpoint", current)
	}
	return current
}
