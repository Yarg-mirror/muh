package config

import (
	"errors"
	"runtime/debug"
)

// errVersionRequested signals -version: ParseFlags prints the
// build version text and exits 0, like -h.
var errVersionRequested = errors.New("version requested")

// buildVersionText renders module, version and VCS stamp when the
// binary carries them (module builds); source builds show (devel).
func buildVersionText() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "uchat (development build)\n"
	}
	version := info.Main.Version
	if version == "" {
		version = "(devel)"
	}
	text := info.Main.Path + " " + version
	if revision := buildSetting(info, "vcs.revision"); len(revision) > 12 {
		text += " " + revision[:12]
	}
	if date := buildSetting(info, "vcs.time"); date != "" {
		text += " " + date
	}
	return text + "\n"
}

func buildSetting(info *debug.BuildInfo, key string) string {
	for _, setting := range info.Settings {
		if setting.Key == key {
			return setting.Value
		}
	}
	return ""
}
