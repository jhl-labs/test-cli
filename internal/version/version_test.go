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
