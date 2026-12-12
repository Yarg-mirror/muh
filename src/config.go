package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
)

const (
	defaultPort     = 34568
	defaultWebPort  = 8080
	defaultWebAddr  = "127.0.0.1"
	defaultLogLevel = "info"
	// Stability: minimum enforced; lower values clamped
	pingMinimalInterval = 15 * time.Second
	pingDefaultInterval = 25 * time.Second
	webShutdownTimeout  = 5 * time.Second
	// Stability: max bytes UTF-8 in HELLO payload
	nameLength = envelope.MaxNameSize
	maxUDPPort = math.MaxUint16
)

type config struct {
	port             int
	bootstrap        string
	pingInterval     time.Duration
	webPort          int
	webAddr          string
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

type networkFlags struct {
	port         *int
	bootstrap    *string
	pingInterval *time.Duration
	webPort      *int
	webAddr      *string
	dbPath       *string
	logLevel     *string
}

type nodeFlags struct {
	apiOnly          *bool
	headless         *bool
	name             *string
	advertise        *string
	stun             *string
	upnpEnabled      *bool
	upnpExternalPort *int
}

func registerNetworkFlags(flagSet *flag.FlagSet, defaults config) networkFlags {
	port := flagSet.Int("port", defaults.port, "UDP port to listen on")
	bootstrap := flagSet.String("bootstrap", defaults.bootstrap,
		"comma-separated bootstrap peers (ip:port)")
	pingInterval := flagSet.Duration("ping-interval", defaults.pingInterval,
		"interval between ping messages")
	webPort := flagSet.Int("web-port", defaults.webPort, "HTTP web server port")
	webAddr := flagSet.String("web-addr", defaults.webAddr,
		"HTTP web server listen address (0.0.0.0 for all interfaces)")
	dbPath := flagSet.String("db", defaults.dbPath,
		"SQLite database path (default: uchat_\x3cport>.db next to the binary)")
	logLevel := flagSet.String("log-level", defaults.logLevel,
		"log level: debug, info, warn, error, grave")
	return networkFlags{
		port: port, bootstrap: bootstrap, pingInterval: pingInterval,
		webPort: webPort, webAddr: webAddr, dbPath: dbPath, logLevel: logLevel,
	}
}

func registerNodeFlags(flagSet *flag.FlagSet, defaults config) nodeFlags {
	apiOnly := flagSet.Bool("api-only", defaults.apiOnly,
		"serve only the API, without the web UI")
	headless := flagSet.Bool("headless", defaults.headless,
		"UDP-only mode: disable the HTTP server")
	name := flagSet.String("name", defaults.name,
		"node name (default: random 16-char alphanumeric)")
	advertise := flagSet.String("advertise", defaults.advertise,
		"public UDP endpoint to advertise (ip:port)")
	stun := flagSet.String("stun", defaults.stun,
		"uchat observer for endpoint discovery (ip:port)")
	upnpEnabled := flagSet.Bool("upnp", defaults.upnpEnabled,
		"try UPnP UDP port mapping")
	upnpExternalPort := flagSet.Int("upnp-external-port", defaults.upnpExternalPort,
		"UPnP external UDP port (0 = local port)")
	return nodeFlags{
		apiOnly: apiOnly, headless: headless, name: name, advertise: advertise,
		stun: stun, upnpEnabled: upnpEnabled, upnpExternalPort: upnpExternalPort,
	}
}

func buildConfig(network networkFlags, node nodeFlags) config {
	return config{
		port:             *network.port,
		bootstrap:        *network.bootstrap,
		pingInterval:     *network.pingInterval,
		webPort:          *network.webPort,
		webAddr:          *network.webAddr,
		dbPath:           *network.dbPath,
		logLevel:         *network.logLevel,
		apiOnly:          *node.apiOnly,
		headless:         *node.headless,
		name:             *node.name,
		advertise:        *node.advertise,
		stun:             *node.stun,
		upnpEnabled:      *node.upnpEnabled,
		upnpExternalPort: *node.upnpExternalPort,
	}
}

// codedDefaults returns the built-in parameter values, before any
// config file or command-line flag is applied.
func codedDefaults() config {
	return config{
		port: defaultPort, pingInterval: pingDefaultInterval,
		webPort: defaultWebPort, webAddr: defaultWebAddr,
		logLevel: defaultLogLevel, upnpEnabled: true,
	}
}

func executableDir() (string, bool) {
	exePath, err := os.Executable()
	if err != nil {
		return ".", false
	}
	return filepath.Dir(exePath), true
}

func withDefaults(cfg config, exeDir string, exeOK bool) config {
	if cfg.pingInterval < pingMinimalInterval {
		cfg.pingInterval = pingMinimalInterval
	}
	if cfg.dbPath == "" {
		cfg.dbPath = defaultDBPath(cfg.port, exeDir, exeOK)
	}
	if cfg.name == "" {
		cfg.name = generateRandomName()
	}
	return cfg
}

func defaultDBPath(port int, exeDir string, exeOK bool) string {
	fileName := fmt.Sprintf("uchat_%d.db", port)
	if !exeOK {
		return fileName
	}
	return filepath.Join(exeDir, fileName)
}

func generateRandomName() string {
	text := rand.Text()
	if len(text) > nameLength {
		return text[:nameLength]
	}
	return text
}
