package main

import (
	"os"

	"github.com/kane/uchat/src/log"
)

func main() {
	cfg := parseFlags()
	logStore := log.NewStore(log.HistorySize)
	log.SetDefault(log.NewLoggerWithStore(os.Stderr, logStore, cfg.logLevel))
	log.Debug("parsed config", "bootstrap", cfg.bootstrap, "name", cfg.name, "port", cfg.port)
	log.Info("application starting", "udp_port", cfg.port,
		"web_port", cfg.webPort, "api_only", cfg.apiOnly,
		"headless", cfg.headless, "name", cfg.name)

	if err := run(cfg, logStore); err != nil {
		log.Error("application failed", "error", err)
		os.Exit(1)
	}
	log.Info("shutdown complete")
}
