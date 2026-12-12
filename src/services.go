package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
	"github.com/Yarg-mirror/muh/src/messaging"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/web"
)

func startServices(cfg config, udpServer *mesh.Server, messageStore *store.Store, logStore *log.Store, broker *web.Broker) (*http.Server, error) {
	service := newMessagingService(cfg, udpServer, messageStore)
	udpServer.StartPing(cfg.pingInterval)
	connectBootstrap(udpServer, cfg.bootstrap)

	go udpServer.Serve()

	var webServer *http.Server
	if cfg.mode != webModeHeadless {
		var err error
		webServer, err = startWebServer(cfg, udpServer, service, messageStore, logStore, broker)
		if err != nil {
			return nil, fmt.Errorf("start web server: %w", err)
		}
	}
	return webServer, nil
}

// newMessagingService plugs messaging into the mesh before Serve. A
// headless node keeps no contacts: the untyped nil disables offers.
func newMessagingService(cfg config, udpServer *mesh.Server, messageStore *store.Store) *messaging.Service {
	if cfg.mode == webModeHeadless {
		// A headless node keeps no messages: it answers REJECT
		// unknown_sender instead of acknowledging what it cannot store.
		return messaging.New(udpServer, nil, nil)
	}
	return messaging.New(udpServer, messageStore, messageStore)
}

func startWebServer(cfg config, udpServer *mesh.Server, service *messaging.Service,
	messageStore *store.Store, logStore *log.Store, broker *web.Broker,
) (*http.Server, error) {
	udpServer.SetEventSink(broker)
	logStore.SetObserver(func(record json.RawMessage) {
		broker.Publish(web.Event{Type: mesh.EventLog, Data: record})
	})
	addr := net.JoinHostPort(cfg.webAddr, strconv.Itoa(cfg.webPort))
	return web.Start(addr, service, messageStore, messageStore,
		udpServer, logStore, broker, cfg.name, cfg.mode == webModeAPIOnly)
}

func connectBootstrap(udpServer *mesh.Server, bootstrap string) {
	for _, bootstrapPeer := range strings.FieldsFunc(bootstrap, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if err := udpServer.Connect(bootstrapPeer); err != nil {
			log.Error("failed to connect to peer", "remote", bootstrapPeer, "error", err)
		}
	}
}
