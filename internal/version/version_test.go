package version

import (
	"runtime/debug"
	"testing"
)

func TestResolvePrefersInjectedValuesThenBuildInfo(t *testing.T) {
	info := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "0123456789abcdef"},
			{Key: "vcs.time", Value: "2026-01-02T03:04:05Z"},
		},
	}
	cases := []struct {
		name                string
		version, commit, at string
		info                *debug.BuildInfo
		want                [3]string
	}{
		{"injected wins", "dev", "abc1234", "today", info, [3]string{"dev", "abc1234", "today"}},
		{"go install", "", "", "", info, [3]string{"v1.2.3", "0123456", "2026-01-02T03:04:05Z"}},
		{"devel build", "", "", "", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, [3]string{"dev", "unknown", "unknown"}},
		{"no build info", "", "", "", nil, [3]string{"dev", "unknown", "unknown"}},
	}
	for _, c := range cases {
		v, commit, date := resolve(c.version, c.commit, c.at, c.info)
		if got := [3]string{v, commit, date}; got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestBannerFormats(t *testing.T) {
	if Short() == "" || Long() == "" || String() == "" {
		t.Error("version strings must never be empty")
	}
}

func TestLongAndStringFormats(t *testing.T) {
	v, c, d := Version, Commit, Date
	defer func() { Version, Commit, Date = v, c, d }()

	Version, Commit, Date = "v1.2.3", "abc1234", "2026-01-02T03:04:05Z"
	if got := Short(); got != "v1.2.3" {
		t.Errorf("Short = %q", got)
	}
	if got := Long(); got != "v1.2.3 (abc1234)" {
		t.Errorf("Long = %q", got)
	}
	if got, want := String(), "test-cli v1.2.3\ncommit: abc1234\nbuilt:  2026-01-02T03:04:05Z"; got != want {
		t.Errorf("String = %q, want %q", got, want)
	}
	for _, commit := range []string{"", "unknown"} {
		Commit = commit
		if got := Long(); got != "v1.2.3" {
			t.Errorf("Long with commit %q = %q, want bare version", commit, got)
		}
	}
}

func TestResolveIgnoresShortRevisionAndUnknownSettings(t *testing.T) {
	info := &debug.BuildInfo{
		Main: debug.Module{Version: "v0.9.0"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "abc"}, // too short to abbreviate
			{Key: "vcs.modified", Value: "true"},
			{Key: "vcs.time", Value: "T1"},
			{Key: "vcs.time", Value: "T2"}, // first value wins
		},
	}
	v, commit, date := resolve("", "", "", info)
	if v != "v0.9.0" || commit != "unknown" || date != "T1" {
		t.Errorf("resolve = %q %q %q", v, commit, date)
	}
	v, commit, date = resolve("v9", "", "injected", info)
	if v != "v9" || commit != "unknown" || date != "injected" {
		t.Errorf("injected values must win: %q %q %q", v, commit, date)
	}
}
