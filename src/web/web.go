// Package web serves the embedded UI and the HTTP API.
package web

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/server"
	"github.com/Yarg-mirror/muh/src/store"
)

const (
	defaultMessagesLimit  = 50
	maxMessagesLimit      = 200
	bytesPerMiB           = 1024 * 1024
	maxBodySize           = bytesPerMiB // 1 MiB
	httpReadHeaderTimeout = 10 * time.Second
	httpReadTimeout       = 30 * time.Second
	httpWriteTimeout      = 45 * time.Second
)

// Sender is anything able to send a message to a peer address.
type Sender interface {
	SendMsg(address, msg string) error
	Connect(address string) error
}

// MessageLister lists stored messages with optional pagination.
type MessageLister interface {
	Messages(limit, offset int) ([]store.Message, error)
	MessagesDesc(limit, offset int) ([]store.Message, error)
}

// PeerLister lists known peer addresses.
type PeerLister interface {
	PeerInfos() []server.PeerInfo
}

// LogSource returns the most recent JSON log records, oldest first.
type LogSource interface {
	Recent(limit int) []json.RawMessage
}

type messageRequest struct {
	Address string `json:"address"`
	Message string `json:"message"`
}

// buildHandler creates the HTTP handler with static routes, API routes,
// and middleware.
func buildHandler(sender Sender, messages MessageLister, peers PeerLister, logs LogSource, broker *Broker, name string, apiOnly bool) http.Handler {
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
	return withSecurityHeaders(handler)
}

// New builds the HTTP server. Static assets are registered by
// registerStaticRoutes and the /api/v1 routes by registerAPIRoutes.
// When apiOnly is true every path outside /api/ returns 404.
func New(addr string, sender Sender, messages MessageLister, peers PeerLister,
	logs LogSource, broker *Broker, name string, apiOnly bool,
) *http.Server {
	handler := buildHandler(sender, messages, peers, logs, broker, name, apiOnly)

	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
	}
}

// Start binds the web server, registers broker.Close on shutdown, and serves
// in a goroutine. It returns the bind error so startup can fail cleanly.
func Start(addr string, sender Sender, messages MessageLister, peers PeerLister,
	logs LogSource, broker *Broker, name string, apiOnly bool,
) (*http.Server, error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", addr, err)
	}
	webServer := New(addr, sender, messages, peers, logs, broker, name, apiOnly)
	webServer.RegisterOnShutdown(broker.Close)
	log.Info("web server listening", "address", listener.Addr().String())
	go func() {
		if err := webServer.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Error("web server error", "error", err)
		}
	}()
	return webServer, nil
}
