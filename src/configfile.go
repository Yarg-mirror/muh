package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/Yarg-mirror/muh/src/log"
)

// fileConfig mirrors the command-line flags in JSON form. Pointer
// fields distinguish an absent key (nil, parameter not set in the
// file) from an explicit zero value.
type fileConfig struct {
	Port             *int    `json:"port"`
	Bootstrap        *string `json:"bootstrap"`
	PingInterval     *string `json:"ping-interval"`
	WebPort          *int    `json:"web-port"`
	WebAddr          *string `json:"web-addr"`
	DBPath           *string `json:"db,omitempty"`
	LogLevel         *string `json:"log-level"`
	APIOnly          *bool   `json:"api-only"`
	Headless         *bool   `json:"headless"`
	Name             *string `json:"name"`
	UPnPEnabled      *bool   `json:"upnp"`
	UPnPExternalPort *int    `json:"upnp-external-port"`
}

// scanConfigFlag finds the last -config occurrence in args, before
// any "--" terminator. It is a pre-scan only: values consumed by
// other flags are not skipped.
func scanConfigFlag(args []string) (string, bool) {
	foundPath := ""
	found := false
	for index, argument := range args {
		if argument == "--" {
			break
		}
		if argument == "-config" || argument == "--config" {
			if index+1 == len(args) {
				break
			}
			foundPath, found = args[index+1], true
		}
		if value, matched := configEqualsValue(argument); matched {
			foundPath, found = value, true
		}
	}
	return foundPath, found
}

func configEqualsValue(argument string) (string, bool) {
	for _, prefix := range []string{"-config=", "--config="} {
		if strings.HasPrefix(argument, prefix) {
			return strings.TrimPrefix(argument, prefix), true
		}
	}
	return "", false
}

// resolveConfigPath returns the explicit path when set, otherwise
// config.json next to the binary (plain name when unknown).
func resolveConfigPath(explicitPath, exeDir string, exeOK bool) string {
	if explicitPath != "" {
		return explicitPath
	}
	if !exeOK {
		return "config.json"
	}
	return filepath.Join(exeDir, "config.json")
}

// loadFileConfig decodes the JSON config at path. Unknown fields
// are logged and ignored; malformed JSON and wrong value types
// remain fatal.
func loadFileConfig(path string) (*fileConfig, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rawFields map[string]json.RawMessage
	if err := json.Unmarshal(content, &rawFields); err != nil {
		return nil, fmt.Errorf("parse config file %s: %w", path, err)
	}
	reportUnknownConfigFields(path, rawFields)
	var fileCfg fileConfig
	if err := json.Unmarshal(content, &fileCfg); err != nil {
		return nil, fmt.Errorf("parse config file %s: %w", path, err)
	}
	return &fileCfg, nil
}

func reportUnknownConfigFields(path string, rawFields map[string]json.RawMessage) {
	fieldNames := make([]string, 0, len(rawFields))
	for fieldName := range rawFields {
		fieldNames = append(fieldNames, fieldName)
	}
	sort.Strings(fieldNames)
	for _, fieldName := range fieldNames {
		if !isKnownConfigField(fieldName) {
			log.Error("unknown field in config file; ignoring it",
				"path", path, "field", fieldName)
		}
	}
}

// knownConfigFields is derived once from the fileConfig JSON tags,
// the single source of truth for config file keys.
var knownConfigFields = buildKnownConfigFields()

func buildKnownConfigFields() map[string]bool {
	cfgType := reflect.TypeOf(fileConfig{})
	fields := make(map[string]bool, cfgType.NumField())
	for index := 0; index < cfgType.NumField(); index++ {
		tag := cfgType.Field(index).Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name != "" && name != "-" {
			fields[name] = true
		}
	}
	return fields
}

func isKnownConfigField(fieldName string) bool {
	return knownConfigFields[strings.ToLower(fieldName)]
}

// overlayValue copies *source into *destination when source is set.
func overlayValue[T any](destination *T, source *T) {
	if source != nil {
		*destination = *source
	}
}

// applyFileDefaults overlays every parameter set in fileCfg onto
// defaults. A nil fileCfg leaves defaults untouched.
func applyFileDefaults(defaults config, fileCfg *fileConfig) (config, error) {
	if fileCfg == nil {
		return defaults, nil
	}
	defaults, err := applyNetworkFileDefaults(defaults, fileCfg)
	if err != nil {
		return config{}, err
	}
	return applyNodeFileDefaults(defaults, fileCfg)
}

func applyNetworkFileDefaults(defaults config, fileCfg *fileConfig) (config, error) {
	if err := validateFilePorts(fileCfg); err != nil {
		return config{}, err
	}
	overlayValue(&defaults.port, fileCfg.Port)
	overlayValue(&defaults.bootstrap, fileCfg.Bootstrap)
	if fileCfg.PingInterval != nil {
		pingInterval, err := time.ParseDuration(*fileCfg.PingInterval)
		if err != nil {
			return config{}, fmt.Errorf("invalid ping-interval in config file: %w", err)
		}
		defaults.pingInterval = pingInterval
	}
	overlayValue(&defaults.webPort, fileCfg.WebPort)
	overlayValue(&defaults.webAddr, fileCfg.WebAddr)
	overlayValue(&defaults.dbPath, fileCfg.DBPath)
	overlayValue(&defaults.logLevel, fileCfg.LogLevel)
	return defaults, nil
}

func validateFilePorts(fileCfg *fileConfig) error {
	if fileCfg.Port != nil && portOutOfRange(*fileCfg.Port) {
		return fmt.Errorf("invalid port in config file: %d", *fileCfg.Port)
	}
	if fileCfg.WebPort != nil && portOutOfRange(*fileCfg.WebPort) {
		return fmt.Errorf("invalid web-port in config file: %d", *fileCfg.WebPort)
	}
	return nil
}

func portOutOfRange(port int) bool {
	return port > maxUDPPort || 0 > port
}

func applyNodeFileDefaults(defaults config, fileCfg *fileConfig) (config, error) {
	apiOnly, headless := defaults.mode.flags()
	overlayValue(&apiOnly, fileCfg.APIOnly)
	overlayValue(&headless, fileCfg.Headless)
	mode, err := parseWebMode(apiOnly, headless)
	if err != nil {
		return config{}, err
	}
	defaults.mode = mode
	overlayValue(&defaults.name, fileCfg.Name)
	overlayValue(&defaults.upnpEnabled, fileCfg.UPnPEnabled)
	overlayValue(&defaults.upnpExternalPort, fileCfg.UPnPExternalPort)
	return defaults, nil
}

// loadConfigLayer loads the file layer at path. It reports whether
// the caller must seed the file after parsing. A missing file is
// seeded whether explicit or default; explicit absence is warned.
func loadConfigLayer(path string, explicit bool) (*fileConfig, bool, error) {
	fileCfg, err := loadFileConfig(path)
	if err == nil {
		return fileCfg, false, nil
	}
	if !os.IsNotExist(err) {
		return nil, false, err
	}
	if explicit {
		log.Warn("explicit config file not found; continuing with defaults and flags",
			"path", path)
	}
	return nil, true, nil
}

// toFileConfig snapshots an effective config as file values. The
// database path is omitted when empty or the computed default, so
// a seeded file stays valid if the binary moves directory.
func toFileConfig(cfg config, exeDir string, exeOK bool) fileConfig {
	pingValue := cfg.pingInterval.String()
	apiOnly, headless := cfg.mode.flags()
	fileCfg := fileConfig{
		Port: &cfg.port, Bootstrap: &cfg.bootstrap,
		PingInterval: &pingValue, WebPort: &cfg.webPort,
		WebAddr: &cfg.webAddr, LogLevel: &cfg.logLevel,
		APIOnly: &apiOnly, Headless: &headless,
		Name:             &cfg.name,
		UPnPEnabled:      &cfg.upnpEnabled,
		UPnPExternalPort: &cfg.upnpExternalPort,
	}
	if cfg.dbPath != "" {
		if cfg.dbPath != defaultDBPath(cfg.port, exeDir, exeOK) {
			fileCfg.DBPath = &cfg.dbPath
		}
	}
	return fileCfg
}

func marshalFileConfig(cfg config, exeDir string, exeOK bool) ([]byte, error) {
	content, err := json.MarshalIndent(toFileConfig(cfg, exeDir, exeOK), "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal config file: %w", err)
	}
	return append(content, '\n'), nil
}

// seedConfigFileIfAbsent creates path with cfg serialized when it
// does not exist yet, reporting whether it wrote the file. An
// existing file is never overwritten.
func seedConfigFileIfAbsent(path string, cfg config, exeDir string, exeOK bool) (bool, error) {
	content, err := marshalFileConfig(cfg, exeDir, exeOK)
	if err != nil {
		return false, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return seedOpenResult(path, err)
	}
	return writeSeedFile(path, file, content)
}

func seedOpenResult(path string, err error) (bool, error) {
	if os.IsExist(err) {
		return false, nil
	}
	return false, fmt.Errorf("create config file %s: %w", path, err)
}

func writeSeedFile(path string, file *os.File, content []byte) (bool, error) {
	_, writeErr := file.Write(content)
	closeErr := file.Close()
	if writeErr != nil {
		return false, fmt.Errorf("write config file %s: %w", path, writeErr)
	}
	if closeErr != nil {
		return false, fmt.Errorf("close config file %s: %w", path, closeErr)
	}
	return true, nil
}

// parseWithDefaults registers every flag with defaults as its
// fallback, parses args, applies the usual computed defaults and
// validates the result. Explicit flags therefore win over the
// file values already folded into defaults.
func parseWithDefaults(args []string, defaults config, configPath, exeDir string, exeOK bool) (config, error) {
	flagSet := flag.NewFlagSet("uchat", flag.ContinueOnError)
	flagSet.String("config", configPath,
		"path to JSON config file (default: config.json next to the binary)")
	network := registerNetworkFlags(flagSet, defaults)
	node := registerNodeFlags(flagSet, defaults)
	if err := flagSet.Parse(args); err != nil {
		return config{}, err
	}
	built, err := buildConfig(network, node)
	if err != nil {
		return config{}, err
	}
	merged := withDefaults(built, exeDir, exeOK)
	if err := validateConfig(merged); err != nil {
		return config{}, err
	}
	return merged, nil
}

func resolveConfigSelection(args []string) (string, bool, error) {
	explicitPath, explicit := scanConfigFlag(args)
	if !explicit {
		if envPath, declared := os.LookupEnv("UCHAT_CONFIG"); declared {
			explicitPath, explicit = envPath, true
		}
	}
	if explicit {
		if explicitPath == "" {
			return "", false, fmt.Errorf("-config requires a path")
		}
	}
	return explicitPath, explicit, nil
}

func applyConfigLayers(fileCfg *fileConfig) (config, bool, error) {
	defaults, err := applyFileDefaults(codedDefaults(), fileCfg)
	if err != nil {
		return config{}, false, err
	}
	defaults, envDeclared, err := applyEnvDefaults(defaults)
	if err != nil {
		return config{}, false, err
	}
	return defaults, envDeclared, nil
}

func resolveDefaults(args []string, exeDir string, exeOK bool) (config, string, bool, error) {
	explicitPath, explicit, err := resolveConfigSelection(args)
	if err != nil {
		return config{}, "", false, err
	}
	configPath := resolveConfigPath(explicitPath, exeDir, exeOK)
	fileCfg, seedAfter, err := loadConfigLayer(configPath, explicit)
	if err != nil {
		return config{}, "", false, err
	}
	defaults, envDeclared, err := applyConfigLayers(fileCfg)
	if err != nil {
		return config{}, "", false, err
	}
	if envDeclared {
		seedAfter = false
	}
	return defaults, configPath, seedAfter, nil
}

// parseFlagsFrom resolves the config file for args, folds file
// then environment under the flag defaults, parses, validates,
// and seeds the file when none existed and no parameter
// environment variable was declared.
func parseFlagsFrom(args []string, exeDir string, exeOK bool) (config, error) {
	defaults, configPath, seedAfter, err := resolveDefaults(args, exeDir, exeOK)
	if err != nil {
		return config{}, err
	}
	merged, err := parseWithDefaults(args, defaults, configPath, exeDir, exeOK)
	if err != nil {
		return config{}, err
	}
	if seedAfter {
		if _, err := seedConfigFileIfAbsent(configPath, merged, exeDir, exeOK); err != nil {
			return config{}, err
		}
	}
	return merged, nil
}

// parseFlags is the process entry point: it parses os.Args and
// exits like the standard flag package on error or -h.
func parseFlags() config {
	exeDir, exeOK := executableDir()
	cfg, err := parseFlagsFrom(os.Args[1:], exeDir, exeOK)
	if err == nil {
		return cfg
	}
	if errors.Is(err, flag.ErrHelp) {
		os.Exit(0)
	}
	fmt.Fprintln(os.Stderr, "invalid configuration:", err)
	os.Exit(2)
	return config{}
}
