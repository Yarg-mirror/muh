// Package web serves the embedded UI and the HTTP API.
package web

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/kane/uchat/src/log"
	"github.com/kane/uchat/src/server"
	"github.com/kane/uchat/src/store"
)

const (
	defaultMessagesLimit  = 50
	maxMessagesLimit      = 200
	maxBodySize           = 1024 * 1024 // 1 MiB
	httpReadHeaderTimeout = 10 * time.Second
	httpReadTimeout       = 30 * time.Second
	httpWriteTimeout      = 45 * time.Second
)

// Sender is anything able to send a message to a peer address.
type Sender interface {
	SendMsg(address, msg string) error
}

// MessageLister lists stored messages with optional pagination.
type MessageLister interface {
	Messages(limit, offset int) ([]store.Message, error)
}

// PeerLister lists known peer addresses.
type PeerLister interface {
	PeerInfos() []server.PeerInfo
	Connect(address string) error
}

// LogSource returns the most recent JSON log records, oldest first.
type LogSource interface {
	Recent(limit int) []json.RawMessage
}

type messageRequest struct {
	Address string `json:"address"`
	Message string `json:"message"`
}

// New builds the HTTP server. Static assets are registered by
// registerStaticRoutes and the /api/v1 routes by registerAPIRoutes.
// When apiOnly is true every path outside /api/ returns 404.
func New(addr string, sender Sender, messages MessageLister, peers PeerLister,
	logs LogSource, broker *Broker, name string, apiOnly bool) *http.Server {

	mux := http.NewServeMux()

	registerStaticRoutes(mux, name)
	registerAPIRoutes(mux, apiHandler{
		sender:   sender,
		messages: messages,
		peers:    peers,
		logs:     logs,
		broker:   broker,
	})

	handler := http.Handler(mux)
	if apiOnly {
		handler = apiOnlyHandler(mux)
	}

	return &http.Server{
		Addr:              addr,
		Handler:           withSecurityHeaders(handler),
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
	}
}

// Start creates the web server, registers broker.Close on shutdown,
// and starts listening in a goroutine. Returns the http.Server.
func Start(addr string, sender Sender, messages MessageLister, peers PeerLister,
	logs LogSource, broker *Broker, name string, apiOnly bool) *http.Server {

	webServer := New(addr, sender, messages, peers, logs, broker, name, apiOnly)
	webServer.RegisterOnShutdown(broker.Close)
	go func() {
		if err := webServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("web server error", "error", err)
		}
	}()
	return webServer
}
