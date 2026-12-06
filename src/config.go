package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	defaultPort         = 34568
	defaultWebPort      = 8080
	pingMinimalInterval = 25 * time.Second
	pingDefaultInterval = 120 * time.Second
	webShutdownTimeout  = 5 * time.Second
	nameLength          = 16
)

type config struct {
	port             int
	bootstrap        string
	pingInterval     time.Duration
	webPort          int
	dbPath           string
	logLevel         string
	apiOnly          bool
	headless         bool
	name             string
	advertise        string
	stun             string
	upnpEnabled      bool
	upnpExternalPort int
}

func parseFlags() config {
	exePath, exeErr := os.Executable()
	exeDir := "."
	if exeErr == nil {
		exeDir = filepath.Dir(exePath)
	}
	defaultDbPath := filepath.Join(exeDir, fmt.Sprintf("uchat_%d.db", defaultPort))
	port := flag.Int("port", defaultPort, "UDP port to listen on")
	bootstrap := flag.String("bootstrap", "",
		"comma-separated bootstrap peers (ip:port)")
	pingInterval := flag.Duration("ping-interval", pingDefaultInterval,
		"interval between ping messages")
	webPort := flag.Int("web-port", defaultWebPort, "HTTP web server port")
	dbPath := flag.String("db", "", fmt.Sprintf("SQLite database path (default: %s)", defaultDbPath))
	logLevel := flag.String("log-level", "info",
		"log level: debug, info, warn, error")
	apiOnly := flag.Bool("api-only", false, "serve only the API, without the web UI")
	headless := flag.Bool("headless", false, "UDP-only mode: disable the HTTP server")
	name := flag.String("name", "", "node name (default: random 16-char alphanumeric)")
	advertise := flag.String("advertise", "", "public UDP endpoint to advertise (ip:port)")
	stun := flag.String("stun", "", "uchat observer for endpoint discovery (ip:port)")
	upnpEnabled := flag.Bool("upnp", true, "try UPnP UDP port mapping")
	upnpExternalPort := flag.Int("upnp-external-port", 0,
		"UPnP external UDP port (0 = local port)")
	flag.Parse()
	if *pingInterval < pingMinimalInterval {
		*pingInterval = pingMinimalInterval
	}
	if *dbPath == "" {
		if exeErr != nil {
			*dbPath = fmt.Sprintf("uchat_%d.db", *port)
		} else {
			*dbPath = filepath.Join(exeDir, fmt.Sprintf("uchat_%d.db", *port))
		}
	}
	if *name == "" {
		*name = generateRandomName(nameLength)
	}
	return config{
		port:             *port,
		bootstrap:        *bootstrap,
		pingInterval:     *pingInterval,
		webPort:          *webPort,
		dbPath:           *dbPath,
		logLevel:         *logLevel,
		apiOnly:          *apiOnly,
		headless:         *headless,
		name:             *name,
		advertise:        *advertise,
		stun:             *stun,
		upnpEnabled:      *upnpEnabled,
		upnpExternalPort: *upnpExternalPort,
	}
}

func generateRandomName(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	name := make([]byte, length)
	raw := make([]byte, length)
	if _, err := rand.Read(raw); err != nil {
		for i := range name {
			name[i] = charset[i%len(charset)]
		}
		return string(name)
	}
	for i := range name {
		name[i] = charset[raw[i]%byte(len(charset))]
	}
	return string(name)
}
