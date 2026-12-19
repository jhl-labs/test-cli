// Package version exposes build metadata injected at link time via -ldflags.
package version

import (
	"fmt"
	"runtime/debug"
)

// These values are overridden at build time with:
//
//	-X github.com/jhl-labs/test-cli/internal/version.Version=v1.2.3
//	-X github.com/jhl-labs/test-cli/internal/version.Commit=abc1234
//	-X github.com/jhl-labs/test-cli/internal/version.Date=2026-06-09T00:00:00Z
//
// They are left empty in source so an explicit -ldflags value (even "dev") is
// distinguishable from "not provided"; init resolves the fallbacks.
var (
	Version string
	Commit  string
	Date    string
)

// init fills in metadata for binaries built without the release -ldflags
// (notably `go install module@version`) from what the Go toolchain embeds.
// Values injected with -ldflags always win.
func init() {
	info, _ := debug.ReadBuildInfo()
	Version, Commit, Date = resolve(Version, Commit, Date, info)
}

// resolve applies the build-info and placeholder fallbacks to any value that
// was not injected.
func resolve(version, commit, date string, info *debug.BuildInfo) (string, string, string) {
	if info != nil {
		if version == "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				if commit == "" && len(setting.Value) >= 7 {
					commit = setting.Value[:7]
				}
			case "vcs.time":
				if date == "" {
					date = setting.Value
				}
			}
		}
	}
	if version == "" {
		version = "dev"
	}
	if commit == "" {
		commit = "unknown"
	}
	if date == "" {
		date = "unknown"
	}
	return version, commit, date
}

// Short returns just the semantic version, e.g. "v1.2.3" or "dev".
func Short() string { return Version }

// Long returns the version with the embedded commit, e.g. "v1.2.3 (abc1234)".
func Long() string {
	if Commit == "" || Commit == "unknown" {
		return Version
	}
	return fmt.Sprintf("%s (%s)", Version, Commit)
}

// String returns the full human-readable build banner.
func String() string {
	return fmt.Sprintf("test-cli %s\ncommit: %s\nbuilt:  %s", Version, Commit, Date)
}
