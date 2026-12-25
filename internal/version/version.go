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
	// Version is the release version, e.g. "v1.2.3"; "dev" when unknown.
	Version string
	// Commit is the abbreviated VCS revision the binary was built from.
	Commit string
	// Date is the build (or commit) timestamp in RFC 3339 form.
	Date string
)

const (
	devVersion = "dev"     // Version placeholder for builds without release metadata
	unknown    = "unknown" // Commit and Date placeholder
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
		commit, date = vcsFallbacks(commit, date, info.Settings)
	}
	return orDefault(version, devVersion), orDefault(commit, unknown), orDefault(date, unknown)
}

// vcsFallbacks fills a missing commit (abbreviated to 7 characters) and date
// from the VCS settings the Go toolchain stamps into the binary.
func vcsFallbacks(commit, date string, settings []debug.BuildSetting) (string, string) {
	for _, setting := range settings {
		switch {
		case setting.Key == "vcs.revision" && commit == "" && len(setting.Value) >= commitAbbrevLen:
			commit = setting.Value[:commitAbbrevLen]
		case setting.Key == "vcs.time" && date == "":
			date = setting.Value
		}
	}
	return commit, date
}

// commitAbbrevLen is the length of the abbreviated commit hash.
const commitAbbrevLen = 7

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// Short returns just the semantic version, e.g. "v1.2.3" or "dev".
func Short() string { return Version }

// Long returns the version with the embedded commit, e.g. "v1.2.3 (abc1234)".
func Long() string {
	if Commit == "" || Commit == unknown {
		return Version
	}
	return fmt.Sprintf("%s (%s)", Version, Commit)
}

// String returns the full human-readable build banner.
func String() string {
	return fmt.Sprintf("test-cli %s\ncommit: %s\nbuilt:  %s", Version, Commit, Date)
}
