package main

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
func applyEnvDefaults(defaults config) (config, bool, error) {
	state := envOverlayState{}
	applyNetworkEnvDefaults(&defaults, &state)
	applyNodeEnvDefaults(&defaults, &state)
	if state.err != nil {
		return config{}, false, state.err
	}
	return defaults, state.declared, nil
}

func applyNetworkEnvDefaults(defaults *config, state *envOverlayState) {
	applyEnvOverlay(state, &defaults.port, "UCHAT_PORT", parsePort)
	applyEnvOverlay(state, &defaults.bootstrap,
		"UCHAT_BOOTSTRAP", parseEnvString)
	applyEnvOverlay(state, &defaults.pingInterval,
		"UCHAT_PING_INTERVAL", time.ParseDuration)
	applyEnvOverlay(state, &defaults.webPort, "UCHAT_WEB_PORT", parsePort)
	applyEnvOverlay(state, &defaults.webAddr,
		"UCHAT_WEB_ADDR", parseEnvString)
	applyEnvOverlay(state, &defaults.dbPath, "UCHAT_DB", parseEnvString)
	applyEnvOverlay(state, &defaults.logLevel,
		"UCHAT_LOG_LEVEL", parseEnvString)
}

func applyNodeEnvDefaults(defaults *config, state *envOverlayState) {
	apiOnly, headless := defaults.mode.flags()
	applyEnvOverlay(state, &apiOnly,
		"UCHAT_API_ONLY", strconv.ParseBool)
	applyEnvOverlay(state, &headless,
		"UCHAT_HEADLESS", strconv.ParseBool)
	if state.err == nil {
		mode, err := parseWebMode(apiOnly, headless)
		if err != nil {
			state.err = err
		} else {
			defaults.mode = mode
		}
	}
	applyEnvOverlay(state, &defaults.name, "UCHAT_NAME", parseEnvString)
	applyEnvOverlay(state, &defaults.upnpEnabled,
		"UCHAT_UPNP", strconv.ParseBool)
	applyEnvOverlay(state, &defaults.upnpExternalPort,
		"UCHAT_UPNP_EXTERNAL_PORT", strconv.Atoi)
}
