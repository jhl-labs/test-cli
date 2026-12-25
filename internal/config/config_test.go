package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDefaultWhenNoFile(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Path != "" {
		t.Errorf("expected empty Path for defaults, got %q", cfg.Path)
	}
	if cfg.OutputDir != "reports/test" {
		t.Errorf("default outputDir = %q", cfg.OutputDir)
	}
	if len(cfg.Formats) == 0 {
		t.Error("default formats empty")
	}
}

func TestLoadAndMergeOverrides(t *testing.T) {
	dir := t.TempDir()
	js := `{
	  "outputDir": "out/reports",
	  "formats": ["json","html"],
	  "failUnder": 85,
	  "failQuality": 70,
	  "baseline": "reports/main.json",
	  "failOnRegression": true,
	  "history": ["reports/one.json", "reports/two.json"],
	  "failOnFlaky": true,
	  "diffBase": "origin/main",
	  "failDiffCoverage": 85,
	  "languages": ["go"],
	  "commands": {"typescript": [["npx","vitest","run"]]}
	}`
	if err := os.WriteFile(filepath.Join(dir, ".test-cli.json"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OutputDir != "out/reports" {
		t.Errorf("outputDir = %q", cfg.OutputDir)
	}
	if cfg.FailUnder != 85 {
		t.Errorf("failUnder = %v", cfg.FailUnder)
	}
	if cfg.FailQuality != 70 {
		t.Errorf("failQuality = %v", cfg.FailQuality)
	}
	if cfg.Baseline != "reports/main.json" || !cfg.FailOnRegression {
		t.Errorf("baseline config = %q, failOnRegression = %v", cfg.Baseline, cfg.FailOnRegression)
	}
	if len(cfg.History) != 2 || cfg.History[0] != "reports/one.json" || !cfg.FailOnFlaky {
		t.Errorf("history config = %v, failOnFlaky = %v", cfg.History, cfg.FailOnFlaky)
	}
	if cfg.DiffBase != "origin/main" || cfg.FailDiffCoverage != 85 {
		t.Errorf("diff config = %q, failDiffCoverage = %v", cfg.DiffBase, cfg.FailDiffCoverage)
	}
	if len(cfg.Formats) != 2 || cfg.Formats[0] != "json" {
		t.Errorf("formats = %v", cfg.Formats)
	}
	if got := cfg.Commands["typescript"]; len(got) != 1 || got[0][0] != "npx" {
		t.Errorf("command override = %v", cfg.Commands["typescript"])
	}
	if cfg.Path == "" {
		t.Error("Path should be set when a file is loaded")
	}
}

func TestLoadWalksUpToParent(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".test-cli.json"), []byte(`{"failUnder":50}`), 0o644); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(child)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FailUnder != 50 {
		t.Errorf("config not discovered from parent: failUnder = %v", cfg.FailUnder)
	}
}

func TestLoadToleratesUnknownFields(t *testing.T) {
	dir := t.TempDir()
	// Forward-compat: an unknown key must not fail the load.
	if err := os.WriteFile(filepath.Join(dir, ".test-cli.json"), []byte(`{"futureKey":true,"failUnder":10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("unknown field should be tolerated: %v", err)
	}
	if cfg.FailUnder != 10 {
		t.Errorf("failUnder = %v", cfg.FailUnder)
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".test-cli.json"), []byte(`{not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Error("expected error for malformed JSON")
	}
}

func TestConfigRejectsTrailingJSONAndUnreadableCandidate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".test-cli.json")
	if err := os.WriteFile(path, []byte(`{} {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("trailing JSON document should be rejected")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("configuration read errors must not be treated as a missing file")
	}
}

func TestConfigTracksExplicitFormats(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".test-cli.json"), []byte(`{"formats":["json"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.HasExplicitFormats() {
		t.Fatal("explicit formats key was not retained")
	}
	if Default().HasExplicitFormats() {
		t.Fatal("built-in default must remain profile-overridable")
	}
}

func TestRiskChurnDaysMerge(t *testing.T) {
	base := Default()
	merge(&base, Config{RiskChurnDays: 30})
	if base.RiskChurnDays != 30 {
		t.Errorf("RiskChurnDays = %d, want 30", base.RiskChurnDays)
	}
}

func TestMergeAppliesOnlyProvidedSettings(t *testing.T) {
	full := Config{
		OutputDir: "out", Formats: []string{"json"}, Languages: []string{"go"},
		FailUnder: 80, FailQuality: 70, Baseline: "base.json", FailOnRegression: true,
		History: []string{"h.json"}, FailOnFlaky: true, DiffBase: "origin/main",
		FailDiffCoverage: 60, RiskChurnDays: 30,
		Commands:        map[string][][]string{"go": {{"go", "test"}}},
		formatsExplicit: true,
	}
	base := Default()
	merge(&base, full)
	if !reflect.DeepEqual(base, full) {
		t.Errorf("full override:\n got %+v\nwant %+v", base, full)
	}

	// Absent, zero and negative values never clear an inherited setting; only
	// the explicit-formats marker always follows the loaded file.
	merge(&base, Config{FailUnder: -1, FailQuality: -1, FailDiffCoverage: -1, RiskChurnDays: -1, Formats: []string{}, Commands: map[string][][]string{}})
	want := full
	want.formatsExplicit = false
	if !reflect.DeepEqual(base, want) {
		t.Errorf("empty override:\n got %+v\nwant %+v", base, want)
	}
}

func TestLoadReportsUnreadableCandidateAndStopsAtNearestFile(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".test-cli.json"), []byte(`{"outputDir":"outer"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "test-cli.json"), []byte(`{"outputDir":"inner"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(nested)
	if err != nil || cfg.OutputDir != "inner" || cfg.Path != filepath.Join(root, "a", "test-cli.json") {
		t.Fatalf("nearest config not used: %+v, err %v", cfg, err)
	}

	// A candidate that exists but is not a readable file is an error, not a
	// reason to fall through to a parent directory's config.
	if err := os.Mkdir(filepath.Join(nested, ".test-cli.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(nested)
	if err == nil || !strings.HasPrefix(err.Error(), "read "+filepath.Join(nested, ".test-cli.json")+": ") {
		t.Fatalf("err = %v, want read error", err)
	}
	if cfg.Path != "" || cfg.OutputDir != Default().OutputDir {
		t.Errorf("failed load must return defaults, got %+v", cfg)
	}
}
