package main

import (
	"os"

	"github.com/Yarg-mirror/muh/src/log"
)

func main() {
	cfg := parseFlags()
	logStore := log.NewStore(log.HistorySize)
	log.SetDefault(log.NewLoggerWithStore(os.Stderr, logStore, cfg.logLevel))
	log.Debug("parsed config", "bootstrap", cfg.bootstrap, "name", cfg.name, "port", cfg.port)
	apiOnly, headless := cfg.mode.flags()
	log.Info("application starting", "udp_port", cfg.port,
		"web_port", cfg.webPort, "api_only", apiOnly,
		"headless", headless, "name", cfg.name)

	if err := run(cfg, logStore); err != nil {
		log.Grave("application failed", "error", err)
	}
	log.Info("shutdown complete")
}
