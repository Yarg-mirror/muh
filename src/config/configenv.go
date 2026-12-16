package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// envOverlayState accumulates whether any UCHAT parameter variable
// was declared and the first parse error encountered.
type envOverlayState struct {
	declared bool
	err      error
}

func parseEnvString(value string) (string, error) {
	return value, nil
}

// parsePort parses an IP port value, rejecting anything outside
// the uint16 range (including negatives).
func parsePort(value string) (int, error) {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return 0, err
	}
	return int(port), nil
}

func applyEnvOverlay[T any](
	state *envOverlayState, destination *T, name string,
	parse func(string) (T, error),
) {
	if state.err != nil {
		return
	}
	value, present := os.LookupEnv(name)
	if !present {
		return
	}
	state.declared = true
	parsed, err := parse(value)
	if err != nil {
		state.err = fmt.Errorf("invalid %s environment variable: %w", name, err)
		return
	}
	*destination = parsed
}

// applyEnvDefaults overlays every declared UCHAT parameter variable
// onto defaults and reports whether any was declared. A declared
// empty string clears the value; declared typed values that do not
// parse are fatal.
func applyEnvDefaults(defaults Config) (Config, bool, error) {
	state := envOverlayState{}
	applyNetworkEnvDefaults(&defaults, &state)
	applyNodeEnvDefaults(&defaults, &state)
	if state.err != nil {
		return Config{}, false, state.err
	}
	return defaults, state.declared, nil
}

func applyNetworkEnvDefaults(defaults *Config, state *envOverlayState) {
	applyEnvOverlay(state, &defaults.Port, "UCHAT_PORT", parsePort)
	applyEnvOverlay(state, &defaults.Bootstrap,
		"UCHAT_BOOTSTRAP", parseEnvString)
	applyEnvOverlay(state, &defaults.PingInterval,
		"UCHAT_PING_INTERVAL", time.ParseDuration)
	applyEnvOverlay(state, &defaults.WebPort, "UCHAT_WEB_PORT", parsePort)
	applyEnvOverlay(state, &defaults.WebAddr,
		"UCHAT_WEB_ADDR", parseEnvString)
	applyEnvOverlay(state, &defaults.DBPath, "UCHAT_DB", parseEnvString)
	applyEnvOverlay(state, &defaults.IdentityFile, "UCHAT_IDENTITY_FILE", parseEnvString)
	applyEnvOverlay(state, &defaults.LogLevel,
		"UCHAT_LOG_LEVEL", parseEnvString)
}

func applyNodeEnvDefaults(defaults *Config, state *envOverlayState) {
	apiOnly, headless := defaults.Mode.flags()
	applyEnvOverlay(state, &apiOnly,
		"UCHAT_API_ONLY", strconv.ParseBool)
	applyEnvOverlay(state, &headless,
		"UCHAT_HEADLESS", strconv.ParseBool)
	mode, modeErr := parseWebMode(apiOnly, headless)
	if state.err == nil && modeErr != nil {
		state.err = modeErr
	}
	if state.err == nil && modeErr == nil {
		defaults.Mode = mode
	}
	applyEnvOverlay(state, &defaults.Name, "UCHAT_NAME", parseEnvString)
	applyEnvOverlay(state, &defaults.UPnPEnabled,
		"UCHAT_UPNP", strconv.ParseBool)
	applyEnvOverlay(state, &defaults.UPnPExternalPort,
		"UCHAT_UPNP_EXTERNAL_PORT", strconv.Atoi)
}
