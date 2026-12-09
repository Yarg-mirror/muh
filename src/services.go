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
	"github.com/Yarg-mirror/muh/src/server"
	"github.com/Yarg-mirror/muh/src/store"
	"github.com/Yarg-mirror/muh/src/web"
)

// startServices starts the ping loop, bootstrap connections, and web server.
func startServices(cfg config, udpServer *server.Server, messageStore *store.Store, logStore *log.Store, broker *web.Broker) (*http.Server, error) {
	udpServer.StartPing(cfg.pingInterval)
	connectBootstrap(udpServer, cfg.bootstrap)

	go udpServer.Serve()

	var webServer *http.Server
	if !cfg.headless {
		var err error
		webServer, err = startWebServer(cfg, udpServer, messageStore, logStore, broker)
		if err != nil {
			return nil, fmt.Errorf("start web server: %w", err)
		}
	}
	return webServer, nil
}

// startWebServer configures and starts the HTTP server.
func startWebServer(cfg config, udpServer *server.Server, messageStore *store.Store,
	logStore *log.Store, broker *web.Broker) (*http.Server, error) {
	udpServer.SetEventSink(broker)
	logStore.SetObserver(func(record json.RawMessage) {
		broker.Publish(web.Event{Type: server.EventLog, Data: record})
	})
	addr := net.JoinHostPort(cfg.webAddr, strconv.Itoa(cfg.webPort))
	return web.Start(addr, udpServer, messageStore,
		udpServer, logStore, broker, cfg.name, cfg.apiOnly)
}

// connectBootstrap connects to each bootstrap peer.
func connectBootstrap(udpServer *server.Server, bootstrap string) {
	for _, bootstrapPeer := range strings.FieldsFunc(bootstrap, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if err := udpServer.Connect(bootstrapPeer); err != nil {
			log.Error("failed to connect to peer", "remote", bootstrapPeer, "error", err)
		}
	}
}
