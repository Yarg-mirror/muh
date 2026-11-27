package main

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/kane/uchat/src/server"
)

func main() {
	done := make(chan struct{})
	go func() {
		server.Start()
		close(done)
	}()

	// Wait for shutdown signal (Ctrl+C / SIGINT)
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	// Wait for the server goroutine to finish its graceful shutdown
	<-done
}