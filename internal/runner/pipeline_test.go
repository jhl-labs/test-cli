package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/jhl-labs/test-cli/internal/config"
	"github.com/jhl-labs/test-cli/internal/model"
)

const passingJUnit = `<testsuite name="s"><testcase name="ok"/></testsuite>`

// script writes an executable POSIX shell script and returns its path.
func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test helper uses a POSIX shell script")
	}
	path := filepath.Join(dir, name)
	writeFile(t, path, "#!/bin/sh\n"+body)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func pythonOverride(argvs ...[]string) config.Config {
	cfg := config.Default()
	cfg.Commands = map[string][][]string{"python": argvs}
	return cfg
}

func TestRunFailsWhenCommandProducesNoArtifacts(t *testing.T) {
	root := t.TempDir()
	cmd := script(t, root, "noop", "echo framework output\nexit 0\n")
	var log bytes.Buffer
	rep, err := Run(context.Background(), Options{
		Root: root, OutDir: filepath.Join(root, "reports"), Languages: []string{"python"},
		Config: pythonOverride([]string{}, []string{cmd, "has space"}), Log: &log,
	})
	if rep != nil || err == nil || err.Error() != "no current test cases were produced for: python" {
		t.Fatalf("report = %v, err = %v", rep, err)
	}
	want := "  python: $ " + cmd + " \"has space\"\nframework output\n  python: no artifacts found\n"
	if log.String() != want {
		t.Errorf("log = %q, want %q", log.String(), want)
	}
}

func TestRunWithoutExecutionToleratesMissingArtifacts(t *testing.T) {
	root := t.TempDir()
	var log bytes.Buffer
	rep, err := Run(context.Background(), Options{
		Root: root, OutDir: filepath.Join(root, "reports"), ToolVersion: "t", Languages: []string{"python", "nope", "python"},
		Config: config.Default(), NoRun: true, Log: &log,
	})
	if err != nil {
		t.Fatal(err)
	}
	if log.String() != "  python: no artifacts found\n" {
		t.Errorf("log = %q", log.String())
	}
	if rep.Schema != model.SchemaID || rep.ToolVersion != "t" || rep.Root != root || len(rep.Languages) != 0 || len(rep.Test.Suites) != 0 {
		t.Errorf("report = %+v", rep)
	}
}

func TestRunCoverageWithoutTestCasesIsNotCurrentEvidence(t *testing.T) {
	root := t.TempDir()
	cmd := script(t, root, "covonly", "printf 'mode: set\\np/a.go:1.1,3.1 2 1\\n' > \"$1/coverage.xml\"\n")
	_, err := Run(context.Background(), Options{
		Root: root, OutDir: filepath.Join(root, "reports"), Languages: []string{"python"},
		Config: pythonOverride([]string{cmd, "{out}"}),
	})
	if err == nil || err.Error() != "no current test cases were produced for: python" {
		t.Fatalf("err = %v", err)
	}
}

func TestRunCommandFailureIsDescribedExactly(t *testing.T) {
	root := t.TempDir()
	cmd := script(t, root, "fail", "printf '%s\\n' '"+passingJUnit+"' > \"$1/junit.xml\"\necho boom\nexit 7\n")
	var log bytes.Buffer
	rep, err := Run(context.Background(), Options{
		Root: root, OutDir: filepath.Join(root, "reports"), Languages: []string{"python"},
		Config: pythonOverride([]string{cmd, "{out}"}), Log: &log,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.Messages; len(got) != 1 || got[0] != "python: test command failed despite producing non-failing test artifacts (exit status 7: boom)" {
		t.Errorf("messages = %q", got)
	}
	var synthetic *model.TestSuite
	for i := range rep.Test.Suites {
		if rep.Test.Suites[i].Name == "python command" {
			synthetic = &rep.Test.Suites[i]
		}
	}
	if synthetic == nil || synthetic.Language != "python" || len(synthetic.Cases) != 1 {
		t.Fatalf("synthetic suite missing: %+v", rep.Test.Suites)
	}
	c := synthetic.Cases[0]
	if c.Name != "[command]" || c.Status != model.StatusError || c.Message != "test command exited unsuccessfully" || c.Detail != "exit status 7: boom" {
		t.Errorf("synthetic case = %+v", c)
	}
	for _, want := range []string{
		"boom\n",
		"  python: command exited with error (exit status 7) — continuing to ingest artifacts\n",
		"  python: parsed 1 suite(s) from junit.xml [junit]\n",
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log %q lacks %q", log.String(), want)
		}
	}
}

func TestRunDoesNotDuplicateFailureAlreadyVisibleInArtifacts(t *testing.T) {
	root := t.TempDir()
	junit := `<testsuite name="s"><testcase name="bad"><failure message="m"/></testcase></testsuite>`
	cmd := script(t, root, "fail", "printf '%s\\n' '"+junit+"' > \"$1/junit.xml\"\nexit 1\n")
	rep, err := Run(context.Background(), Options{
		Root: root, OutDir: filepath.Join(root, "reports"), Languages: []string{"python"},
		Config: pythonOverride([]string{cmd, "{out}"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Test.Suites) != 1 || len(rep.Messages) != 0 || rep.Test.Summary.Failed != 1 || rep.Test.Summary.Errors != 0 {
		t.Errorf("suites = %+v messages = %q summary = %+v", rep.Test.Suites, rep.Messages, rep.Test.Summary)
	}
}

func TestRunSkippedArtifactMessages(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "reports")
	writeFile(t, filepath.Join(out, "raw", "go", "gotest.json"), "not json and not xml")
	writeFile(t, filepath.Join(out, "raw", "go", "coverage.out"), "garbage")
	rep, err := Run(context.Background(), Options{
		Root: root, OutDir: out, Languages: []string{"go"}, Config: config.Default(), NoRun: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Messages) != 2 ||
		!strings.HasPrefix(rep.Messages[0], "go: skipped test report gotest.json (") ||
		!strings.HasPrefix(rep.Messages[1], "go: skipped coverage coverage.out (") {
		t.Errorf("messages = %q", rep.Messages)
	}
	if len(rep.Languages) != 0 {
		t.Errorf("languages = %v, want none from unparseable artifacts", rep.Languages)
	}
}

func TestExplicitIngestLanguageAttribution(t *testing.T) {
	dir := t.TempDir()
	junit := filepath.Join(dir, "junit.xml")
	jacoco := filepath.Join(dir, "jacoco.xml")
	missing := filepath.Join(dir, "missing.xml")
	writeFile(t, junit, passingJUnit)
	writeFile(t, jacoco, `<report name="r"><package name="com/x"><sourcefile name="A.java"><line nr="1" mi="0" ci="1" mb="0" cb="0"/></sourcefile></package></report>`)
	var log bytes.Buffer
	rep, err := Run(context.Background(), Options{
		Root: dir, OutDir: filepath.Join(dir, "out"), Config: config.Default(), NoRun: true, SkipDetect: true,
		IngestTests: []string{junit, missing}, IngestCoverage: []string{jacoco, missing, jacoco}, Log: &log,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Languages, []string{"java"}) {
		t.Errorf("languages = %v", rep.Languages)
	}
	// The JUnit suite carries no language; the only known one (JaCoCo → java) is adopted.
	if rep.Test.Suites[0].Language != "java" || len(rep.Coverage.Files) != 1 || rep.Coverage.Files[0].Language != "java" {
		t.Errorf("suite=%q coverage=%+v", rep.Test.Suites[0].Language, rep.Coverage.Files)
	}
	if len(rep.Messages) != 2 || !strings.HasPrefix(rep.Messages[0], "ingest "+missing+": ") || !strings.HasPrefix(rep.Messages[1], "ingest "+missing+": ") {
		t.Errorf("messages = %q", rep.Messages)
	}
	if want := "ingest: 1 suite(s) from junit.xml [junit]\ningest: 1 file(s) from jacoco.xml [jacoco]\n"; log.String() != want {
		t.Errorf("log = %q, want %q", log.String(), want)
	}
}

func TestExplicitIngestInfersLanguageFromDirectoryAndSource(t *testing.T) {
	dir := t.TempDir()
	junit := filepath.Join(dir, "raw", "Rust", "junit.xml")
	lcov := filepath.Join(dir, "lcov.info")
	writeFile(t, junit, passingJUnit)
	writeFile(t, lcov, "SF:src/app.ts\nDA:1,1\nend_of_record\nSF:lib/tool.py\nDA:1,0\nend_of_record\n")
	rep, err := Run(context.Background(), Options{
		Root: dir, OutDir: filepath.Join(dir, "out"), Config: config.Default(), NoRun: true, SkipDetect: true,
		IngestTests: []string{junit}, IngestCoverage: []string{lcov},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Test.Suites[0].Language != "rust" {
		t.Errorf("suite language = %q, want rust from the artifact directory", rep.Test.Suites[0].Language)
	}
	got := map[string]string{}
	for _, f := range rep.Coverage.Files {
		got[f.Path] = f.Language
	}
	if want := map[string]string{"src/app.ts": "typescript", "lib/tool.py": "python"}; !reflect.DeepEqual(got, want) {
		t.Errorf("coverage languages = %v, want %v", got, want)
	}
	if len(rep.Languages) != 3 {
		t.Errorf("languages = %v, want python, rust and typescript", rep.Languages)
	}
}

func TestReconcileExplicitLanguages(t *testing.T) {
	mixed := &model.Report{}
	mixed.Test.Suites = []model.TestSuite{{Language: "go"}, {}}
	mixed.Coverage.Files = []model.FileCoverage{{Language: "python"}, {}}
	set := map[string]bool{}
	reconcileExplicitLanguages(mixed, set)
	if mixed.Test.Suites[1].Language != "" || mixed.Coverage.Files[1].Language != "" {
		t.Error("ambiguous languages must not be guessed")
	}
	if !reflect.DeepEqual(set, map[string]bool{"go": true, "python": true}) {
		t.Errorf("set = %v", set)
	}

	single := &model.Report{}
	single.Test.Suites = []model.TestSuite{{}, {Language: "go"}}
	single.Coverage.Files = []model.FileCoverage{{}}
	set = map[string]bool{}
	reconcileExplicitLanguages(single, set)
	if single.Test.Suites[0].Language != "go" || single.Coverage.Files[0].Language != "go" || !reflect.DeepEqual(set, map[string]bool{"go": true}) {
		t.Errorf("single language not adopted: %+v %+v %v", single.Test.Suites, single.Coverage.Files, set)
	}

	none := &model.Report{}
	none.Test.Suites = []model.TestSuite{{}}
	set = map[string]bool{}
	reconcileExplicitLanguages(none, set)
	if none.Test.Suites[0].Language != "" || len(set) != 0 {
		t.Error("no known language: nothing to adopt")
	}
}

func TestArtifactPathLanguage(t *testing.T) {
	cases := map[string]string{
		"reports/raw/python/junit.xml": "python",
		"out/PY/coverage.xml":          "python",
		"ci/javascript/junit.xml":      "typescript",
		"js/lcov.info":                 "typescript",
		"golang/coverage.out":          "go",
		"dotnet/a/b.xml":               "csharp",
		"kotlin/jacoco.xml":            "java",
		"a/../rust/junit.xml":          "rust",
		"artifacts/junit.xml":          "",
		"pythonic/junit.xml":           "",
	}
	for path, want := range cases {
		if got := artifactPathLanguage(filepath.FromSlash(path)); got != want {
			t.Errorf("artifactPathLanguage(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestUniquePathsKeepsFirstSpelling(t *testing.T) {
	got := uniquePaths([]string{"a/b.xml", "./a/b.xml", "a/../a/b.xml", "c.xml"})
	if want := []string{"a/b.xml", "c.xml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("uniquePaths = %v, want %v", got, want)
	}
}

func TestSelectAdaptersFallsBackToConfigThenDetection(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module x\n")
	names := func(opts Options) []string {
		var out []string
		for _, a := range selectAdapters(opts) {
			out = append(out, a.Name)
		}
		return out
	}
	cfg := config.Default()
	if got := names(Options{Root: root, Config: cfg}); !reflect.DeepEqual(got, []string{"go"}) {
		t.Errorf("detected = %v", got)
	}
	cfg.Languages = []string{"rust", "unknown", "java"}
	if got := names(Options{Root: root, Config: cfg}); !reflect.DeepEqual(got, []string{"rust", "java"}) {
		t.Errorf("config languages = %v", got)
	}
	if got := names(Options{Root: root, Config: cfg, Languages: []string{"python"}}); !reflect.DeepEqual(got, []string{"python"}) {
		t.Errorf("explicit languages = %v", got)
	}
}

func TestReportOutputExclusion(t *testing.T) {
	root := t.TempDir()
	if got := reportOutputExclusion(root, root); got != "" {
		t.Errorf("output dir equal to root must not be excluded, got %q", got)
	}
	out := filepath.Join(root, "reports")
	if got := reportOutputExclusion(root, out); got != out {
		t.Errorf("exclusion = %q, want %q", got, out)
	}
}

func TestAlignCoveragePathsRelativeSourceRootAndNoRoot(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	writeFile(t, filepath.Join(root, "src", "pkg", "mod.py"), "x = 1\n")
	if err := os.MkdirAll(filepath.Join(root, "src", "dir.py"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := []model.FileCoverage{
		{Path: "mod.py"},
		{Path: "dir.py"}, // a directory is not a source file
		{Path: filepath.ToSlash(filepath.Join(root, "src", "missing.py"))},
	}
	want := []string{"src/pkg/mod.py", "dir.py", files[2].Path}
	alignCoveragePaths(files, []string{"src", "src/pkg"}, root)
	for i, w := range want {
		if files[i].Path != w {
			t.Errorf("files[%d].Path = %q, want %q", i, files[i].Path, w)
		}
	}
	untouched := []model.FileCoverage{{Path: filepath.ToSlash(filepath.Join(root, "src", "pkg", "mod.py"))}}
	before := untouched[0].Path
	alignCoveragePaths(untouched, nil, "")
	if untouched[0].Path != before {
		t.Errorf("empty root must leave paths untouched, got %q", untouched[0].Path)
	}
}

func TestSnapshotArtifactsSkipsUnreadableAndDetectsNewFiles(t *testing.T) {
	root := t.TempDir()
	raw := filepath.Join(root, "raw")
	existing := filepath.Join(root, "target", "a.xml")
	created := filepath.Join(root, "target", "b.xml")
	writeFile(t, existing, "a")
	previous := snapshotArtifacts([]string{existing, created})
	if len(previous) != 1 {
		t.Fatalf("snapshot = %v, want only the readable file", previous)
	}
	writeFile(t, created, "b")
	got := currentArtifacts([]string{existing, created, filepath.Join(root, "target", "gone.xml")}, raw, previous)
	if !reflect.DeepEqual(got, []string{created}) {
		t.Errorf("current = %v, want only the newly created artifact", got)
	}
}
