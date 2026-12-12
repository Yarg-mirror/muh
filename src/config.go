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

// networkFlags holds the pointers registered for network-related flags.
type networkFlags struct {
	port         *int
	bootstrap    *string
	pingInterval *time.Duration
	webPort      *int
	webAddr      *string
	dbPath       *string
	logLevel     *string
}

// nodeFlags holds the pointers registered for node-related flags.
type nodeFlags struct {
	apiOnly          *bool
	headless         *bool
	name             *string
	advertise        *string
	stun             *string
	upnpEnabled      *bool
	upnpExternalPort *int
}

// registerNetworkFlags registers the network-related flags.
func registerNetworkFlags() networkFlags {
	port := flag.Int("port", defaultPort, "UDP port to listen on")
	bootstrap := flag.String("bootstrap", "",
		"comma-separated bootstrap peers (ip:port)")
	pingInterval := flag.Duration("ping-interval", pingDefaultInterval,
		"interval between ping messages")
	webPort := flag.Int("web-port", defaultWebPort, "HTTP web server port")
	webAddr := flag.String("web-addr", defaultWebAddr,
		"HTTP web server listen address (0.0.0.0 for all interfaces)")
	dbPath := flag.String("db", "",
		"SQLite database path (default: uchat_\x3cport>.db next to the binary)")
	logLevel := flag.String("log-level", defaultLogLevel,
		"log level: debug, info, warn, error, grave")
	return networkFlags{
		port: port, bootstrap: bootstrap, pingInterval: pingInterval,
		webPort: webPort, webAddr: webAddr, dbPath: dbPath, logLevel: logLevel,
	}
}

// registerNodeFlags registers the node-related flags.
func registerNodeFlags() nodeFlags {
	apiOnly := flag.Bool("api-only", false, "serve only the API, without the web UI")
	headless := flag.Bool("headless", false, "UDP-only mode: disable the HTTP server")
	name := flag.String("name", "", "node name (default: random 16-char alphanumeric)")
	advertise := flag.String("advertise", "", "public UDP endpoint to advertise (ip:port)")
	stun := flag.String("stun", "", "uchat observer for endpoint discovery (ip:port)")
	upnpEnabled := flag.Bool("upnp", true, "try UPnP UDP port mapping")
	upnpExternalPort := flag.Int("upnp-external-port", 0,
		"UPnP external UDP port (0 = local port)")
	return nodeFlags{
		apiOnly: apiOnly, headless: headless, name: name, advertise: advertise,
		stun: stun, upnpEnabled: upnpEnabled, upnpExternalPort: upnpExternalPort,
	}
}

// buildConfig assembles the config from the registered flag values.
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

func parseFlags() config {
	exeDir, exeOK := executableDir()
	network := registerNetworkFlags()
	node := registerNodeFlags()
	flag.Parse()
	return withDefaults(buildConfig(network, node), exeDir, exeOK)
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
