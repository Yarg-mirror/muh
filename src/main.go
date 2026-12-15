package main

import (
	"os"

	"github.com/Yarg-mirror/muh/src/config"
	"github.com/Yarg-mirror/muh/src/log"
)

func main() {
	cfg := config.ParseFlags()
	logStore := log.NewStore(log.HistorySize)
	log.SetDefault(log.NewLoggerWithStore(os.Stderr, logStore, cfg.LogLevel))
	log.Debug("parsed config", "bootstrap", cfg.Bootstrap,
		"name", cfg.Name, "port", cfg.Port)
	log.Info("application starting", "udp_port", cfg.Port,
		"web_port", cfg.WebPort, "api_only", cfg.Mode.IsAPIOnly(),
		"headless", cfg.Mode.IsHeadless(), "name", cfg.Name)

	if err := run(cfg, logStore); err != nil {
		log.Grave("application failed", "error", err)
	}
	log.Info("shutdown complete")
}
