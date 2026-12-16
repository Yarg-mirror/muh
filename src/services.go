package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/Yarg-mirror/muh/src/config"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/messaging"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/web"
)

func startServices(cfg config.Config, udpServer *mesh.Server, messageStore *store.Store, logStore *log.Store, broker *web.Broker) (*http.Server, error) {
	service := newMessagingService(cfg, udpServer, messageStore)
	udpServer.StartPing(cfg.PingInterval)
	connectBootstrap(udpServer, cfg.Bootstrap)

	go udpServer.Serve()

	var webServer *http.Server
	if cfg.Mode == config.WebModeHeadless {
		return webServer, nil
	}
	var err error
	webServer, err = startWebServer(cfg, udpServer, service, messageStore, logStore, broker)
	if err != nil {
		return nil, fmt.Errorf("start web server: %w", err)
	}
	return webServer, nil
}

// newMessagingService plugs messaging into the mesh before Serve. A
// headless node keeps no contacts: the untyped nil disables offers.
// In web modes the service starts locked and auto-unlocks an existing
// iterations==0 identity row; a missing or encrypted row stays locked
// until the user unlocks through the web UI.
func newMessagingService(cfg config.Config, udpServer *mesh.Server, messageStore *store.Store) *messaging.Service {
	if cfg.Mode == config.WebModeHeadless {
		// A headless node keeps no messages: it answers REJECT
		// unknown_sender instead of acknowledging what it cannot store.
		return messaging.New(udpServer, nil, nil)
	}
	service := messaging.New(udpServer, messageStore, messageStore)
	if cfg.IdentityFile != "" {
		service.SetIdentityFile(cfg.IdentityFile)
	}
	service.SetLockedMode(true)
	if err := service.AutoUnlock(); err != nil {
		log.Debug("identity not auto-unlocked", "error", err)
	}
	return service
}

func startWebServer(cfg config.Config, udpServer *mesh.Server, service *messaging.Service,
	messageStore *store.Store, logStore *log.Store, broker *web.Broker,
) (*http.Server, error) {
	udpServer.SetEventSink(broker)
	logStore.SetObserver(func(record json.RawMessage) {
		broker.Publish(web.Event{Type: mesh.EventLog, Data: record})
	})
	addr := net.JoinHostPort(cfg.WebAddr, strconv.Itoa(cfg.WebPort))
	return web.Start(addr, service, service, service, messageStore, messageStore,
		udpServer, logStore, broker, cfg.Name, cfg.Mode == config.WebModeAPIOnly, service)
}

func connectBootstrap(udpServer *mesh.Server, bootstrap string) {
	for _, bootstrapPeer := range strings.FieldsFunc(bootstrap, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if err := udpServer.Connect(bootstrapPeer); err != nil {
			log.Error("failed to connect to peer", "remote", bootstrapPeer, "error", err)
		}
	}
}
