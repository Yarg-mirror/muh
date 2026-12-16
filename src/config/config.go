package config

import (
	"crypto/rand"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/mesh"
)

const (
	defaultPort     = 34568
	defaultWebPort  = 8080
	defaultWebAddr  = "127.0.0.1"
	defaultLogLevel = "info"
	// Stability: minimum enforced; lower values clamped
	pingMinimalInterval = 15 * time.Second
	pingDefaultInterval = 25 * time.Second
	// Stability: max bytes UTF-8 in HELLO payload
	nameLength = envelope.MaxNameSize
	maxUDPPort = math.MaxUint16
)

// WebMode is the closed serving Mode: full web UI, API only, or
// headless (no HTTP server). Built once by parseWebMode.
type WebMode int

const (
	WebModeUI WebMode = iota
	WebModeAPIOnly
	WebModeHeadless
)

// parseWebMode builds a WebMode from the api-only and headless
// inputs of one configuration layer.
func parseWebMode(apiOnly, headless bool) (WebMode, error) {
	switch {
	case apiOnly && headless:
		return WebModeUI, fmt.Errorf("-headless and -api-only are mutually exclusive")
	case apiOnly:
		return WebModeAPIOnly, nil
	case headless:
		return WebModeHeadless, nil
	default:
		return WebModeUI, nil
	}
}

// flags returns the api-only and headless inputs matching mode,
// for the flag/file/env frontiers that still speak booleans.
func (mode WebMode) flags() (apiOnly, headless bool) {
	return mode == WebModeAPIOnly, mode == WebModeHeadless
}

// IsAPIOnly reports whether the mode serves only the API.
func (mode WebMode) IsAPIOnly() bool {
	return mode == WebModeAPIOnly
}

// IsHeadless reports whether the mode disables the HTTP server.
func (mode WebMode) IsHeadless() bool {
	return mode == WebModeHeadless
}

type Config struct {
	Port             int
	Bootstrap        string
	PingInterval     time.Duration
	WebPort          int
	WebAddr          string
	DBPath           string
	IdentityFile     string
	LogLevel         string
	Mode             WebMode
	Name             string
	UPnPEnabled      bool
	UPnPExternalPort int
}

type networkFlags struct {
	port         *int
	bootstrap    *string
	pingInterval *time.Duration
	webPort      *int
	webAddr      *string
	dbPath       *string
	identityFile *string
	logLevel     *string
}

type nodeFlags struct {
	apiOnly          *bool
	headless         *bool
	name             *string
	upnpEnabled      *bool
	upnpExternalPort *int
}

func registerNetworkFlags(flagSet *flag.FlagSet, defaults Config) networkFlags {
	port := flagSet.Int("port", defaults.Port, "UDP port to listen on")
	bootstrap := flagSet.String("bootstrap", defaults.Bootstrap,
		"comma-separated bootstrap peers (ip:port)")
	pingInterval := flagSet.Duration("ping-interval", defaults.PingInterval,
		"interval between ping messages")
	webPort := flagSet.Int("web-port", defaults.WebPort, "HTTP web server port")
	webAddr := flagSet.String("web-addr", defaults.WebAddr,
		"HTTP web server listen address (0.0.0.0 for all interfaces)")
	dbPath := flagSet.String("db", defaults.DBPath,
		"SQLite database path (default: uchat_\x3cport>.db next to the binary)")
	identityFile := flagSet.String("identity-file", defaults.IdentityFile,
		"external encrypted identity seed file (default: identity table in the database)")
	logLevel := flagSet.String("log-level", defaults.LogLevel,
		"log level: debug, info, warn, error, grave")
	return networkFlags{
		port: port, bootstrap: bootstrap, pingInterval: pingInterval,
		webPort: webPort, webAddr: webAddr, dbPath: dbPath, identityFile: identityFile, logLevel: logLevel,
	}
}

func registerNodeFlags(flagSet *flag.FlagSet, defaults Config) nodeFlags {
	apiOnlyDefault, headlessDefault := defaults.Mode.flags()
	apiOnly := flagSet.Bool("api-only", apiOnlyDefault,
		"serve only the API, without the web UI")
	headless := flagSet.Bool("headless", headlessDefault,
		"UDP-only mode: disable the HTTP server")
	name := flagSet.String("name", defaults.Name,
		"node name (default: random 16-char alphanumeric)")
	upnpEnabled := flagSet.Bool("upnp", defaults.UPnPEnabled,
		"try UPnP UDP port mapping")
	upnpExternalPort := flagSet.Int("upnp-external-port", defaults.UPnPExternalPort,
		"UPnP external UDP port (0 = local port)")
	return nodeFlags{
		apiOnly: apiOnly, headless: headless, name: name,
		upnpEnabled: upnpEnabled, upnpExternalPort: upnpExternalPort,
	}
}

func buildConfig(network networkFlags, node nodeFlags) (Config, error) {
	mode, err := parseWebMode(*node.apiOnly, *node.headless)
	if err != nil {
		return Config{}, err
	}
	return Config{
		Port:             *network.port,
		Bootstrap:        *network.bootstrap,
		PingInterval:     *network.pingInterval,
		WebPort:          *network.webPort,
		WebAddr:          *network.webAddr,
		DBPath:           *network.dbPath,
		IdentityFile:     *network.identityFile,
		LogLevel:         *network.logLevel,
		Mode:             mode,
		Name:             *node.name,
		UPnPEnabled:      *node.upnpEnabled,
		UPnPExternalPort: *node.upnpExternalPort,
	}, nil
}

// codedDefaults returns the built-in parameter values, before any
// config file or command-line flag is applied.
func codedDefaults() Config {
	return Config{
		Port: defaultPort, PingInterval: pingDefaultInterval,
		WebPort: defaultWebPort, WebAddr: defaultWebAddr,
		LogLevel: defaultLogLevel, UPnPEnabled: true,
	}
}

// executableDirectory carries the binary directory and whether it
// could be determined; unfound means bare filenames (cwd-relative).
type executableDirectory struct {
	path  string
	found bool
}

func currentExecutableDirectory() executableDirectory {
	exePath, err := os.Executable()
	if err != nil {
		return executableDirectory{path: ".", found: false}
	}
	return executableDirectory{path: filepath.Dir(exePath), found: true}
}

// finalizeConfig is the single config construction point: computed
// defaults first, then validation. It is idempotent, so calling it
// on an already-finalized config (parse then run) is a no-op
// beyond revalidation. It deliberately does not fill LogLevel:
// an empty level stays invalid (fail-fast, see ValidLevelName).
// Finalize applies computed defaults then validates, resolving the
// executable directory itself. Idempotent on finalized configs.
func (cfg Config) Finalize() (Config, error) {
	return finalizeConfig(cfg, currentExecutableDirectory())
}

func validateConfig(cfg Config) error {
	if portOutOfRange(cfg.Port) {
		return fmt.Errorf("invalid UDP port %d", cfg.Port)
	}
	if portOutOfRange(cfg.WebPort) {
		return fmt.Errorf("invalid web port %d", cfg.WebPort)
	}
	if 0 > cfg.UPnPExternalPort || cfg.UPnPExternalPort > maxUDPPort {
		return fmt.Errorf("invalid UPnP external port %d", cfg.UPnPExternalPort)
	}
	if err := mesh.ValidateName(cfg.Name); err != nil {
		return fmt.Errorf("invalid node name: %w", err)
	}
	if !log.ValidLevelName(cfg.LogLevel) {
		return fmt.Errorf("invalid log level %q", cfg.LogLevel)
	}
	return nil
}

func finalizeConfig(cfg Config, exeDir executableDirectory) (Config, error) {
	merged := withDefaults(cfg, exeDir)
	if err := validateConfig(merged); err != nil {
		return Config{}, err
	}
	return merged, nil
}

func withDefaults(cfg Config, exeDir executableDirectory) Config {
	if cfg.PingInterval < pingMinimalInterval {
		cfg.PingInterval = pingMinimalInterval
	}
	if cfg.DBPath == "" {
		cfg.DBPath = defaultDBPath(cfg.Port, exeDir)
	}
	if cfg.Name == "" {
		cfg.Name = generateRandomName()
	}
	return cfg
}

func defaultDBPath(port int, exeDir executableDirectory) string {
	fileName := fmt.Sprintf("uchat_%d.db", port)
	if !exeDir.found {
		return fileName
	}
	return filepath.Join(exeDir.path, fileName)
}

func generateRandomName() string {
	text := rand.Text()
	if len(text) > nameLength {
		return text[:nameLength]
	}
	return text
}
