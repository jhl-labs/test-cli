package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jhl-labs/test-cli/internal/model"
)

// These tests pin the observable contract of the run/ingest/analyze/report/
// detect commands: exit codes, exact diagnostics, and the files written.

const greenJUnit = `<testsuite name="s"><testcase name="ok"/></testsuite>`

func writeTestFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeReportFixture stores a normalized report with one test case of the given
// status and returns its path.
func writeReportFixture(t *testing.T, path, status string, generated int64) string {
	t.Helper()
	rep := model.Report{
		Schema:      model.SchemaID,
		GeneratedAt: time.Unix(generated, 0).UTC(),
		Test:        model.TestReport{Suites: []model.TestSuite{{Name: "s", Cases: []model.TestCase{{Name: "sometimes", Status: status}}}}},
	}
	rep.Normalize()
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	return writeTestFile(t, path, string(data))
}

type cliResult struct {
	code           int
	stdout, stderr string
}

func runCLI(args ...string) cliResult {
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return cliResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func (r cliResult) expect(t *testing.T, code int, stderr string) {
	t.Helper()
	if r.code != code {
		t.Errorf("exit = %d, want %d; stderr: %s", r.code, code, r.stderr)
	}
	if r.stderr != stderr {
		t.Errorf("stderr = %q, want %q", r.stderr, stderr)
	}
}

func (r cliResult) expectContains(t *testing.T, code int, fragment string) {
	t.Helper()
	if r.code != code {
		t.Errorf("exit = %d, want %d; stderr: %s", r.code, code, r.stderr)
	}
	if !strings.Contains(r.stderr, fragment) {
		t.Errorf("stderr = %q, want it to contain %q", r.stderr, fragment)
	}
}

func assertFiles(t *testing.T, dir string, present, absent []string) {
	t.Helper()
	for _, name := range present {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected %s to be written: %v", name, err)
		}
	}
	for _, name := range absent {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s should not have been written", name)
		}
	}
}

func TestReportUsageErrors(t *testing.T) {
	dir := t.TempDir()
	reportPath := writeReportFixture(t, filepath.Join(dir, "report.json"), model.StatusPassed, 100)
	notDir := filepath.Join(dir, "missing-root")
	absNotDir, err := filepath.Abs(notDir)
	if err != nil {
		t.Fatal(err)
	}
	const thresholds = "test-cli: coverage and quality thresholds must be between 0 and 100\n"
	tests := map[string]struct {
		args   []string
		stderr string
	}{
		"unknown profile":         {[]string{"--in", reportPath, "--profile", "fast"}, "test-cli: unknown profile \"fast\" (expected default, ci, or release)\n"},
		"negative timeout":        {[]string{"--in", reportPath, "--timeout", "-1s"}, "test-cli: timeout must not be negative\n"},
		"fail-under too high":     {[]string{"--in", reportPath, "--fail-under", "101"}, thresholds},
		"fail-under negative":     {[]string{"--in", reportPath, "--fail-under", "-1"}, thresholds},
		"fail-quality too high":   {[]string{"--in", reportPath, "--fail-quality", "101"}, thresholds},
		"fail-quality negative":   {[]string{"--in", reportPath, "--fail-quality", "-1"}, thresholds},
		"diff coverage too high":  {[]string{"--in", reportPath, "--fail-diff-coverage", "100.5"}, thresholds},
		"diff coverage negative":  {[]string{"--in", reportPath, "--fail-diff-coverage", "-0.5"}, thresholds},
		"regression no baseline":  {[]string{"--in", reportPath, "--fail-on-regression"}, "test-cli: --fail-on-regression requires --baseline\n"},
		"flaky no history":        {[]string{"--in", reportPath, "--fail-on-flaky"}, "test-cli: --fail-on-flaky requires at least two --history reports\n"},
		"flaky duplicate history": {[]string{"--in", reportPath, "--fail-on-flaky", "--history", "a.json", "--history", "a.json"}, "test-cli: --fail-on-flaky requires at least two --history reports\n"},
		"diff gate no base":       {[]string{"--in", reportPath, "--fail-diff-coverage", "80"}, "test-cli: --fail-diff-coverage requires --diff-base\n"},
		"no input":                {[]string{"--format", "json"}, "test-cli report: provide --in report.json (or a path argument)\n"},
		"source root missing":     {[]string{"--in", reportPath, "--source-root", notDir}, "test-cli: source root is not a readable directory: " + absNotDir + "\n"},
		"source root is a file":   {[]string{"--in", reportPath, "--source-root", reportPath}, "test-cli: source root is not a readable directory: " + reportPath + "\n"},
		"diff needs source root":  {[]string{"--in", reportPath, "--diff-base", "HEAD"}, "test-cli: report --diff-base requires an explicit --source-root\n"},
		"blank source root":       {[]string{"--in", reportPath, "--source-root", "  ", "--diff-base", "HEAD"}, "test-cli: report --diff-base requires an explicit --source-root\n"},
		"empty output dir":        {[]string{"--in", reportPath, "-o", " "}, "test-cli: output directory must not be empty\n"},
		"unknown format":          {[]string{"--in", reportPath, "--format", "yaml"}, "test-cli: unknown format \"yaml\"\n"},
		"no formats":              {[]string{"--in", reportPath, "--format", ","}, "test-cli: at least one report format is required\n"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runCLI(append([]string{"report"}, tc.args...)...).expect(t, ExitUsage, tc.stderr)
		})
	}

	t.Run("extra positional", func(t *testing.T) {
		got := runCLI("report", reportPath, "second.json")
		if got.code != ExitUsage {
			t.Errorf("exit = %d, want usage; stderr: %s", got.code, got.stderr)
		}
	})
	t.Run("unknown flag", func(t *testing.T) {
		runCLI("report", "--in", reportPath, "--bogus").expectContains(t, ExitUsage, "flag provided but not defined: -bogus")
	})
}

func TestReportRunFailures(t *testing.T) {
	dir := t.TempDir()
	reportPath := writeReportFixture(t, filepath.Join(dir, "report.json"), model.StatusPassed, 100)
	invalid := writeTestFile(t, filepath.Join(dir, "invalid.json"), "{not json")
	missing := filepath.Join(dir, "missing.json")
	plainDir := filepath.Join(dir, "plain")
	if err := os.MkdirAll(plainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")

	runCLI("report", "--in", missing).expectContains(t, ExitRunFailure, "test-cli: open "+missing)
	runCLI("report", "--in", invalid).expectContains(t, ExitRunFailure, "test-cli: invalid report.json: ")
	runCLI("report", "--in", reportPath, "--baseline", missing, "-o", out).expectContains(t, ExitRunFailure, "test-cli: baseline: open "+missing)
	runCLI("report", "--in", reportPath, "--baseline", invalid, "-o", out).expectContains(t, ExitRunFailure, "test-cli: baseline: invalid report.json: ")
	runCLI("report", "--in", reportPath, "--history", missing, "-o", out).expectContains(t, ExitRunFailure, "test-cli: history: "+missing+": open ")
	runCLI("report", "--in", reportPath, "--history", invalid, "-o", out).expectContains(t, ExitRunFailure, "test-cli: history: "+invalid+": invalid report.json: ")
	runCLI("report", "--in", reportPath, "--source-root", plainDir, "--diff-base", "HEAD", "-o", out).
		expectContains(t, ExitRunFailure, "test-cli: changed-line analysis: ")
	// Nothing may be rendered when the pipeline fails before rendering.
	if _, err := os.Stat(out); err == nil {
		t.Errorf("output directory was created despite a failed run")
	}

	t.Run("render failure", func(t *testing.T) {
		blocked := writeTestFile(t, filepath.Join(dir, "blocked"), "file, not a directory")
		runCLI("report", "--in", reportPath, "-o", blocked, "--format", "json").expectContains(t, ExitRunFailure, "test-cli: mkdir "+blocked)
	})
}

func TestReportFormatsAndOutputLocation(t *testing.T) {
	allFiles := []string{"report.json", "junit.xml", "coverage.cobertura.xml", "report.md", "index.html"}
	tests := map[string]struct {
		args       []string
		present    []string
		wantStdout bool
	}{
		"default profile": {nil, []string{"report.md", "index.html"}, true},
		"ci profile":      {[]string{"--profile", "ci"}, []string{"report.json", "junit.xml", "coverage.cobertura.xml", "index.html"}, true},
		"release profile": {[]string{"--profile", "release"}, []string{"report.json", "junit.xml", "coverage.cobertura.xml", "report.md", "index.html"}, false},
		"explicit format": {[]string{"--profile", "release", "--formats", "junit"}, []string{"junit.xml"}, false},
		"stdout only":     {[]string{"--format", "stdout"}, nil, true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			// The input deliberately is not named report.json so that a
			// rendered report.json is distinguishable from the input.
			reportPath := writeReportFixture(t, filepath.Join(dir, "input.json"), model.StatusPassed, 100)
			// Positional input; output defaults to the input's directory.
			got := runCLI(append([]string{"report", reportPath}, tc.args...)...)
			if got.code != ExitOK {
				t.Fatalf("exit = %d: %s", got.code, got.stderr)
			}
			var absent []string
			for _, name := range allFiles {
				if !containsString(tc.present, name) {
					absent = append(absent, name)
				}
			}
			assertFiles(t, dir, tc.present, absent)
			if (got.stdout != "") != tc.wantStdout {
				t.Errorf("stdout summary printed = %v, want %v", got.stdout != "", tc.wantStdout)
			}
		})
	}

	t.Run("wrote lines use absolute paths without a source root", func(t *testing.T) {
		dir := t.TempDir()
		reportPath := writeReportFixture(t, filepath.Join(dir, "input.json"), model.StatusPassed, 100)
		out := filepath.Join(dir, "out")
		runCLI("report", "--in", reportPath, "-o", out, "--format", "json,junit").
			expect(t, ExitOK, "wrote "+filepath.Join(out, "report.json")+"\nwrote "+filepath.Join(out, "junit.xml")+"\n")
	})
	t.Run("wrote lines are relative to the source root", func(t *testing.T) {
		dir := t.TempDir()
		reportPath := writeReportFixture(t, filepath.Join(dir, "input.json"), model.StatusPassed, 100)
		runCLI("report", "--in", reportPath, "--source-root", dir, "-o", filepath.Join(dir, "out"), "--format", "json").
			expect(t, ExitOK, "wrote "+filepath.Join("out", "report.json")+"\n")
	})
	t.Run("--in wins over the positional argument", func(t *testing.T) {
		dir := t.TempDir()
		reportPath := writeReportFixture(t, filepath.Join(dir, "in", "input.json"), model.StatusPassed, 100)
		got := runCLI("report", "--in", reportPath, filepath.Join(dir, "ignored.json"), "--format", "json")
		if got.code != ExitOK {
			t.Fatalf("exit = %d: %s", got.code, got.stderr)
		}
		assertFiles(t, filepath.Join(dir, "in"), []string{"report.json"}, nil)
	})
	t.Run("re-render stamps the current schema", func(t *testing.T) {
		dir := t.TempDir()
		reportPath := writeTestFile(t, filepath.Join(dir, "old.json"), `{"schema":"test-cli/report@1","test":{"suites":[{"name":"s","cases":[{"name":"ok","status":"passed"}]}]}}`)
		out := filepath.Join(dir, "out")
		if got := runCLI("report", "--in", reportPath, "-o", out, "--format", "json"); got.code != ExitOK {
			t.Fatalf("exit = %d: %s", got.code, got.stderr)
		}
		rep, _ := readReportJSON(t, filepath.Join(out, "report.json"))
		if rep.Schema != model.SchemaID || rep.Test.Summary.Total != 1 {
			t.Errorf("schema = %q total = %d", rep.Schema, rep.Test.Summary.Total)
		}
	})
}

func TestReportGates(t *testing.T) {
	dir := t.TempDir()
	passing := writeReportFixture(t, filepath.Join(dir, "passing.json"), model.StatusPassed, 100)
	failing := writeReportFixture(t, filepath.Join(dir, "failing.json"), model.StatusFailed, 200)
	other := writeReportFixture(t, filepath.Join(dir, "other.json"), model.StatusPassed, 300)
	out := filepath.Join(dir, "out")
	base := []string{"report", "-o", out, "--format", "json"}
	run := func(args ...string) cliResult { return runCLI(append(append([]string{}, base...), args...)...) }

	run("--in", failing).expect(t, ExitTestFailure, "wrote "+filepath.Join(out, "report.json")+"\n")
	run("--in", passing, "--fail-under", "80").
		expectContains(t, ExitTestFailure, "test-cli: line coverage is unavailable; threshold 80.0% cannot be satisfied\n")
	run("--in", passing, "--fail-quality", "100").expectContains(t, ExitTestFailure, " is below threshold 100\n")
	run("--in", passing, "--baseline", passing, "--fail-on-regression").expect(t, ExitOK, "wrote "+filepath.Join(out, "report.json")+"\n")
	run("--in", failing, "--baseline", passing, "--fail-on-regression").expectContains(t, ExitTestFailure, "wrote ")
	run("--in", passing, "--history", failing, "--history", other, "--fail-on-flaky").
		expectContains(t, ExitTestFailure, "test-cli: 1 flaky test candidate(s) found across 3 runs\n")
	// Two history files describing the same run are one observation.
	duplicate := writeReportFixture(t, filepath.Join(dir, "duplicate.json"), model.StatusPassed, 100)
	run("--in", passing, "--history", passing, "--history", duplicate, "--fail-on-flaky").
		expect(t, ExitUsage, "test-cli: --fail-on-flaky requires two distinct historical run observations\n")
}

func TestGateExitCodeOrderAndMessages(t *testing.T) {
	passing := model.TestReport{Summary: model.TestSummary{Total: 1, Passed: 1}}
	covered := func(pct float64) model.CoverageReport {
		return model.CoverageReport{Summary: model.CoverageSummary{Lines: model.Metric{Total: 10, Covered: 5, Pct: pct}}}
	}
	tests := map[string]struct {
		rep    model.Report
		gates  gateThresholds
		code   int
		stderr string
	}{
		"failing tests win": {
			rep:   model.Report{Test: model.TestReport{Summary: model.TestSummary{Total: 1, Failed: 1}}},
			gates: gateThresholds{failUnder: 80}, code: ExitTestFailure,
		},
		"coverage below": {
			rep: model.Report{Test: passing, Coverage: covered(50)}, gates: gateThresholds{failUnder: 80},
			code: ExitTestFailure, stderr: "test-cli: line coverage 50.0% is below threshold 80.0%\n",
		},
		"coverage met": {rep: model.Report{Test: passing, Coverage: covered(80)}, gates: gateThresholds{failUnder: 80}},
		"quality below": {
			rep: model.Report{Test: passing, Quality: model.QualityReport{Score: 59}}, gates: gateThresholds{failQuality: 60},
			code: ExitTestFailure, stderr: "test-cli: quality score 59 is below threshold 60\n",
		},
		"changed files without evidence": {
			rep:   model.Report{Test: passing, Quality: model.QualityReport{Changes: &model.ChangeAnalysis{SourceFilesChanged: 2, FilesWithoutCoverage: 2}}},
			gates: gateThresholds{failDiffCoverage: 80}, code: ExitTestFailure,
			stderr: "test-cli: 2 changed source file(s) lack line-level coverage evidence\n",
		},
		"changed-line coverage below": {
			rep:   model.Report{Test: passing, Quality: model.QualityReport{Changes: &model.ChangeAnalysis{SourceFilesChanged: 1, CoverableLines: 4, CoveragePct: 25}}},
			gates: gateThresholds{failDiffCoverage: 80}, code: ExitTestFailure,
			stderr: "test-cli: changed-line coverage 25.0% is below threshold 80.0%\n",
		},
		"no changed source passes": {
			rep:   model.Report{Test: passing, Quality: model.QualityReport{Changes: &model.ChangeAnalysis{CoverableLines: 4, CoveragePct: 25}}},
			gates: gateThresholds{failDiffCoverage: 80},
		},
		"no coverable changed lines passes": {
			rep:   model.Report{Test: passing, Quality: model.QualityReport{Changes: &model.ChangeAnalysis{SourceFilesChanged: 1}}},
			gates: gateThresholds{failDiffCoverage: 80},
		},
		"regression": {
			rep:   model.Report{Test: passing, Quality: model.QualityReport{Comparison: &model.QualityComparison{Regressed: true}}},
			gates: gateThresholds{failOnRegression: true}, code: ExitTestFailure,
			stderr: "test-cli: quality regressed against the baseline report\n",
		},
		"regression not gated": {rep: model.Report{Test: passing, Quality: model.QualityReport{Comparison: &model.QualityComparison{Regressed: true}}}},
		"flaky": {
			rep:   model.Report{Test: passing, Quality: model.QualityReport{History: &model.QualityHistory{Runs: 4, FlakyTests: []model.FlakyTest{{}, {}}}}},
			gates: gateThresholds{failOnFlaky: true}, code: ExitTestFailure,
			stderr: "test-cli: 2 flaky test candidate(s) found across 4 runs\n",
		},
		"coverage is reported before quality": {
			rep:   model.Report{Test: passing, Coverage: covered(10), Quality: model.QualityReport{Score: 1}},
			gates: gateThresholds{failUnder: 80, failQuality: 60}, code: ExitTestFailure,
			stderr: "test-cli: line coverage 10.0% is below threshold 80.0%\n",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := gateExitCode(&tc.rep, tc.gates, &stderr); code != tc.code {
				t.Errorf("exit = %d, want %d", code, tc.code)
			}
			if stderr.String() != tc.stderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tc.stderr)
			}
		})
	}
}

func TestExecuteUsageErrorsFromFlagsAndConfig(t *testing.T) {
	plain := t.TempDir()
	withConfig := func(config string) string {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, ".test-cli.json"), config)
		return dir
	}
	file := writeTestFile(t, filepath.Join(plain, "file.txt"), "x")
	const thresholds = "test-cli: coverage and quality thresholds must be between 0 and 100\n"
	const configured = "test-cli: configured coverage and quality thresholds must be between 0 and 100\n"
	tests := map[string]struct {
		args   []string
		stderr string
	}{
		"unknown profile":            {[]string{plain, "--profile", "fast"}, "test-cli: unknown profile \"fast\" (expected default, ci, or release)\n"},
		"negative timeout":           {[]string{plain, "--timeout", "-1s"}, "test-cli: timeout must not be negative\n"},
		"fail-quality range":         {[]string{plain, "--fail-quality", "101"}, thresholds},
		"fail-diff-coverage range":   {[]string{plain, "--fail-diff-coverage", "-1"}, thresholds},
		"target is a file":           {[]string{file}, "test-cli: target is not a readable directory: " + file + "\n"},
		"empty language":             {[]string{plain, "--lang", ","}, "test-cli: language must not be empty\n"},
		"unknown language":           {[]string{plain, "--language", "cobol"}, "test-cli: unknown language \"cobol\"\n"},
		"unknown config language":    {[]string{withConfig(`{"languages":["cobol"]}`)}, "test-cli: unknown language \"cobol\"\n"},
		"regression without base":    {[]string{plain, "--fail-on-regression"}, "test-cli: --fail-on-regression requires --baseline (or config baseline)\n"},
		"config regression no base":  {[]string{withConfig(`{"failOnRegression":true}`)}, "test-cli: --fail-on-regression requires --baseline (or config baseline)\n"},
		"flaky without history":      {[]string{plain, "--fail-on-flaky"}, "test-cli: --fail-on-flaky requires at least two --history reports (or config history)\n"},
		"config flaky one history":   {[]string{withConfig(`{"failOnFlaky":true,"history":["a.json","./a.json"]}`)}, "test-cli: --fail-on-flaky requires at least two --history reports (or config history)\n"},
		"diff gate without base":     {[]string{plain, "--fail-diff-coverage", "80"}, "test-cli: --fail-diff-coverage requires --diff-base (or config diffBase)\n"},
		"config diff gate no base":   {[]string{withConfig(`{"failDiffCoverage":80}`)}, "test-cli: --fail-diff-coverage requires --diff-base (or config diffBase)\n"},
		"config fail-under range":    {[]string{withConfig(`{"failUnder":101}`)}, configured},
		"config fail-quality range":  {[]string{withConfig(`{"failQuality":101}`)}, configured},
		"empty output flag":          {[]string{plain, "-o", ""}, "test-cli: output directory must not be empty\n"},
		"empty config output":        {[]string{withConfig(`{"outputDir":" "}`)}, "test-cli: output directory must not be empty\n"},
		"unknown format":             {[]string{plain, "--format", "yaml"}, "test-cli: unknown format \"yaml\"\n"},
		"no formats":                 {[]string{plain, "--formats", ","}, "test-cli: at least one report format is required\n"},
		"empty config format":        {[]string{withConfig(`{"formats":["json"," "]}`)}, "test-cli: format must not be empty\n"},
		"override unknown language":  {[]string{withConfig(`{"commands":{"cobol":[["cobc"]]}}`)}, "test-cli: config: command override uses unknown language \"cobol\"\n"},
		"override without argv":      {[]string{withConfig(`{"commands":{"go":[["go","test"],[]]}}`)}, "test-cli: config: command override go[1] has no executable\n"},
		"override blank executable":  {[]string{withConfig(`{"commands":{"go":[[" ","test"]]}}`)}, "test-cli: config: command override go[0] has no executable\n"},
		"first bad override by name": {[]string{withConfig(`{"commands":{"zzz":[["x"]],"go":[[]]}}`)}, "test-cli: config: command override go[0] has no executable\n"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runCLI(append([]string{"analyze"}, tc.args...)...).expect(t, ExitUsage, tc.stderr)
		})
	}

	t.Run("invalid config is a run failure", func(t *testing.T) {
		runCLI("analyze", withConfig(`{not json`)).expectContains(t, ExitRunFailure, "test-cli: ")
	})
}

func TestRunWithoutEvidenceIsRunFailure(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	for _, command := range []string{"run", "scan", "diagnose", "ingest", "analyze"} {
		t.Run(command, func(t *testing.T) {
			got := runCLI(command, dir, "--no-run", "--quiet", "-o", out)
			got.expectContains(t, ExitRunFailure, "test-cli: no test results or coverage were produced\n")
			if got.stdout != "" {
				t.Errorf("stdout = %q, want empty", got.stdout)
			}
			if _, err := os.Stat(out); err == nil {
				t.Error("output directory was created although nothing was produced")
			}
		})
	}
}

func TestRunNoRunIngestsExplicitArtifactsAndLogsBanner(t *testing.T) {
	dir := t.TempDir()
	junit := writeTestFile(t, filepath.Join(dir, "junit.xml"), greenJUnit)
	out := filepath.Join(dir, "out")
	got := runCLI("run", dir, "--no-run", "--tests", junit, "-o", out, "--format", "json")
	if got.code != ExitOK {
		t.Fatalf("exit = %d: %s", got.code, got.stderr)
	}
	if !strings.HasPrefix(got.stderr, "test-cli ") || !strings.Contains(got.stderr, " — "+dir+"\n") {
		t.Errorf("progress banner missing: %q", got.stderr)
	}
	if !strings.HasSuffix(got.stderr, "wrote "+filepath.Join("out", "report.json")+"\n") {
		t.Errorf("wrote line should be relative to the target: %q", got.stderr)
	}
	if got.stdout != "" {
		t.Errorf("stdout should stay empty for file-only formats: %q", got.stdout)
	}

	quiet := runCLI("run", dir, "--no-run", "--quiet", "--tests", junit, "-o", out, "--format", "json,stdout")
	quiet.expect(t, ExitOK, "wrote "+filepath.Join("out", "report.json")+"\n")
	if quiet.stdout == "" {
		t.Error("stdout format should print the summary")
	}
}

func TestExecuteRunFailuresAfterRunning(t *testing.T) {
	dir := t.TempDir()
	junit := writeTestFile(t, filepath.Join(dir, "junit.xml"), greenJUnit)
	invalid := writeTestFile(t, filepath.Join(dir, "invalid.json"), "{not json")
	missing := filepath.Join(dir, "missing.json")
	out := filepath.Join(dir, "out")
	base := []string{"ingest", dir, "--quiet", "--tests", junit, "-o", out, "--format", "json"}
	run := func(args ...string) cliResult { return runCLI(append(append([]string{}, base...), args...)...) }

	run("--baseline", missing).expectContains(t, ExitRunFailure, "test-cli: baseline: open "+missing)
	run("--baseline", invalid).expectContains(t, ExitRunFailure, "test-cli: baseline: invalid report.json: ")
	run("--history", missing).expectContains(t, ExitRunFailure, "test-cli: history: "+missing+": open ")
	run("--diff-base", "HEAD").expectContains(t, ExitRunFailure, "test-cli: changed-line analysis: ")
	if _, err := os.Stat(out); err == nil {
		t.Error("reports were rendered despite a failed analysis step")
	}

	a := writeReportFixture(t, filepath.Join(dir, "a.json"), model.StatusPassed, 100)
	b := writeReportFixture(t, filepath.Join(dir, "b.json"), model.StatusPassed, 100)
	run("--history", a, "--history", b, "--fail-on-flaky").
		expect(t, ExitUsage, "test-cli: --fail-on-flaky requires two distinct historical run observations\n")
}

func TestConfigRelativeBaselineHistoryAndGates(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "project")
	writeReportFixture(t, filepath.Join(project, "reports", "base.json"), model.StatusPassed, 100)
	writeReportFixture(t, filepath.Join(project, "reports", "h1.json"), model.StatusFailed, 200)
	writeReportFixture(t, filepath.Join(project, "reports", "h2.json"), model.StatusPassed, 300)
	writeTestFile(t, filepath.Join(project, ".test-cli.json"),
		`{"baseline":"reports/base.json","failOnRegression":true,"history":["reports/h1.json","reports/h2.json"],"failOnFlaky":true,"formats":["json"]}`)
	junit := writeTestFile(t, filepath.Join(project, "junit.xml"), `<testsuite name="s"><testcase name="sometimes"/></testsuite>`)
	out := filepath.Join(dir, "out")

	// Run from an unrelated working directory: config-relative paths must be
	// resolved against the config file, not the process working directory.
	t.Chdir(dir)
	got := runCLI("ingest", project, "--quiet", "--tests", junit, "-o", out)
	got.expectContains(t, ExitTestFailure, "test-cli: 1 flaky test candidate(s) found across 3 runs\n")
	rep, _ := readReportJSON(t, filepath.Join(out, "report.json"))
	if rep.Quality.Comparison == nil || rep.Quality.History == nil || rep.Quality.History.Runs != 3 {
		t.Errorf("config baseline/history were not applied: comparison=%v history=%+v", rep.Quality.Comparison, rep.Quality.History)
	}

	// Explicit flags replace the configured values.
	override := runCLI("ingest", project, "--quiet", "--tests", junit, "-o", out, "--fail-on-flaky=false", "--fail-on-regression=false")
	override.expect(t, ExitOK, "wrote "+filepath.Join("..", "out", "report.json")+"\n")
}

func TestConfigRelativePaths(t *testing.T) {
	configPath := filepath.Join("cfg", ".test-cli.json")
	abs := filepath.Join(string(filepath.Separator), "abs", "h.json")
	got := configRelativePaths([]string{"h1.json", "", abs}, configPath)
	want := []string{filepath.Join("cfg", "h1.json"), "", abs}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("resolved = %q, want %q", got, want)
	}
	if got := configRelativePaths([]string{"h1.json"}, ""); len(got) != 1 || got[0] != "h1.json" {
		t.Errorf("paths without a config file must be unchanged: %q", got)
	}
	if got := configRelativePaths(nil, configPath); got == nil || len(got) != 0 {
		t.Errorf("nil input should yield an empty non-nil slice: %#v", got)
	}
}

func TestUniquePathsKeepsFirstSpelling(t *testing.T) {
	got := uniquePaths([]string{" a.json ", "", "./a.json", "b.json", "  "})
	if strings.Join(got, "|") != "a.json|b.json" {
		t.Errorf("unique = %q", []string(got))
	}
}

func TestDetectTextOutput(t *testing.T) {
	empty := t.TempDir()
	got := runCLI("detect", empty)
	if got.code != ExitOK || got.stderr != "" {
		t.Fatalf("exit = %d stderr = %q", got.code, got.stderr)
	}
	if !strings.HasPrefix(got.stdout, "root: "+empty+"\n\n") {
		t.Errorf("missing root header: %q", got.stdout)
	}
	if !strings.Contains(got.stdout, "  — Go                     not detected\n") {
		t.Errorf("missing aligned not-detected row: %q", got.stdout)
	}
	if !strings.HasSuffix(got.stdout, "\nNo supported languages detected.\n") {
		t.Errorf("missing empty-project footer: %q", got.stdout)
	}

	project := t.TempDir()
	missingTool := filepath.Join(project, "missing-tool")
	ready := filepath.Join(project, "tool.sh")
	writeTestFile(t, ready, "#!/bin/sh\n")
	if err := os.Chmod(ready, 0o755); err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(map[string]any{"commands": map[string][][]string{"go": {{ready}}, "rust": {{missingTool}}}})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(project, ".test-cli.json"), string(config))
	got = runCLI("detect", project)
	if got.code != ExitOK {
		t.Fatalf("exit = %d stderr = %q", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, "  ✓ Go                     ready (configured command "+ready+")\n") {
		t.Errorf("missing ready row: %q", got.stdout)
	}
	if !strings.Contains(got.stdout, "  ! Rust                   detected, missing configured command "+missingTool+" (executable \""+missingTool+"\" not found)\n") {
		t.Errorf("missing not-ready row: %q", got.stdout)
	}
	if strings.Contains(got.stdout, "No supported languages detected.") {
		t.Errorf("footer printed although languages were detected: %q", got.stdout)
	}

	runCLI("detect", project, "extra").expectContains(t, ExitUsage, "")
	bad := t.TempDir()
	writeTestFile(t, filepath.Join(bad, ".test-cli.json"), "{not json")
	runCLI("detect", bad).expectContains(t, ExitRunFailure, "test-cli: ")
	runCLI("doctor", bad).expectContains(t, ExitRunFailure, "test-cli: ")
}

func TestDoctorReportsMissingAndAllToolchains(t *testing.T) {
	project := t.TempDir()
	missingTool := filepath.Join(project, "missing-tool")
	config, err := json.Marshal(map[string]any{"commands": map[string][][]string{"rust": {{missingTool}}}})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(project, ".test-cli.json"), string(config))
	got := runCLI("doctor", project)
	got.expect(t, ExitEnvironment, "\n1 detected language(s) are missing a toolchain.\n")
	want := "test-cli doctor — " + project + "\n\n  ✗ Rust                   missing: configured command " + missingTool + " (executable \"" + missingTool + "\" not found)\n"
	if got.stdout != want {
		t.Errorf("stdout = %q, want %q", got.stdout, want)
	}

	empty := t.TempDir()
	got = runCLI("doctor", empty)
	got.expect(t, ExitOK, "")
	if got.stdout != "test-cli doctor — "+empty+"\n\n  no supported languages detected (use --all to list every toolchain)\n\nAll detected toolchains are available.\n" {
		t.Errorf("stdout = %q", got.stdout)
	}
}

func TestValidSkillNameBoundaries(t *testing.T) {
	for name, want := range map[string]bool{
		"a": true, "test-runner": true, "a1-b2": true, strings.Repeat("a", 64): true,
		"": false, strings.Repeat("a", 65): false, "-a": false, "a-": false, "a--b": false,
		"A": false, "a_b": false, "a b": false, "é": false,
	} {
		if got := validSkillName(name); got != want {
			t.Errorf("validSkillName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestGenerateSkillRejectsPositionalAndUnwritableOutput(t *testing.T) {
	runCLI("generate-skill", "extra").expect(t, ExitUsage, "test-cli generate-skill: unexpected positional argument \"extra\"\n")
	dir := t.TempDir()
	blocked := writeTestFile(t, filepath.Join(dir, "blocked"), "file")
	runCLI("generate-skill", "--out", blocked).expectContains(t, ExitRunFailure, "test-cli: mkdir ")
}
