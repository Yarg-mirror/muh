package main

import (
	"context"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
)

const webShutdownTimeout = 5 * time.Second

// waitForShutdown blocks until signal and then shuts down the web server.
func waitForShutdown(webServer *http.Server, udpServer *mesh.Server) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-ctx.Done()

	log.Info("shutting down")
	if webServer != nil {
		shutdownWeb(webServer)
	}
	closeUDPServer(udpServer)
}

// closeUDPServer closes the UDP server when present.
func closeUDPServer(udpServer *mesh.Server) {
	if udpServer == nil {
		return
	}
	if err := udpServer.Close(); err != nil {
		log.Error("UDP server shutdown error", "error", err)
	}
}

// shutdownWeb gracefully shuts down the HTTP server with timeout.
func shutdownWeb(webServer *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), webShutdownTimeout)
	defer cancel()
	if err := webServer.Shutdown(ctx); err != nil {
		log.Error("web server shutdown error", "error", err)
	}
}
