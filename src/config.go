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

// webMode is the closed serving mode: full web UI, API only, or
// headless (no HTTP server). Built once by parseWebMode.
type webMode int

const (
	webModeUI webMode = iota
	webModeAPIOnly
	webModeHeadless
)

// parseWebMode builds a webMode from the api-only and headless
// inputs of one configuration layer.
func parseWebMode(apiOnly, headless bool) (webMode, error) {
	switch {
	case apiOnly && headless:
		return webModeUI, fmt.Errorf("-headless and -api-only are mutually exclusive")
	case apiOnly:
		return webModeAPIOnly, nil
	case headless:
		return webModeHeadless, nil
	default:
		return webModeUI, nil
	}
}

// flags returns the api-only and headless inputs matching mode,
// for the flag/file/env frontiers that still speak booleans.
func (mode webMode) flags() (apiOnly, headless bool) {
	return mode == webModeAPIOnly, mode == webModeHeadless
}

type config struct {
	port             int
	bootstrap        string
	pingInterval     time.Duration
	webPort          int
	webAddr          string
	dbPath           string
	logLevel         string
	mode             webMode
	name             string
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
	apiOnlyDefault, headlessDefault := defaults.mode.flags()
	apiOnly := flagSet.Bool("api-only", apiOnlyDefault,
		"serve only the API, without the web UI")
	headless := flagSet.Bool("headless", headlessDefault,
		"UDP-only mode: disable the HTTP server")
	name := flagSet.String("name", defaults.name,
		"node name (default: random 16-char alphanumeric)")
	upnpEnabled := flagSet.Bool("upnp", defaults.upnpEnabled,
		"try UPnP UDP port mapping")
	upnpExternalPort := flagSet.Int("upnp-external-port", defaults.upnpExternalPort,
		"UPnP external UDP port (0 = local port)")
	return nodeFlags{
		apiOnly: apiOnly, headless: headless, name: name,
		upnpEnabled: upnpEnabled, upnpExternalPort: upnpExternalPort,
	}
}

func buildConfig(network networkFlags, node nodeFlags) (config, error) {
	mode, err := parseWebMode(*node.apiOnly, *node.headless)
	if err != nil {
		return config{}, err
	}
	return config{
		port:             *network.port,
		bootstrap:        *network.bootstrap,
		pingInterval:     *network.pingInterval,
		webPort:          *network.webPort,
		webAddr:          *network.webAddr,
		dbPath:           *network.dbPath,
		logLevel:         *network.logLevel,
		mode:             mode,
		name:             *node.name,
		upnpEnabled:      *node.upnpEnabled,
		upnpExternalPort: *node.upnpExternalPort,
	}, nil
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

// finalizeConfig is the single config construction point: computed
// defaults first, then validation. It is idempotent, so calling it
// on an already-finalized config (parse then run) is a no-op
// beyond revalidation. It deliberately does not fill logLevel:
// an empty level stays invalid (fail-fast, see ValidLevelName).
func finalizeConfig(cfg config, exeDir string, exeOK bool) (config, error) {
	merged := withDefaults(cfg, exeDir, exeOK)
	if err := validateConfig(merged); err != nil {
		return config{}, err
	}
	return merged, nil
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
