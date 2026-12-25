package analysis

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jhl-labs/test-cli/internal/model"
)

// The golden files under testdata/golden pin the complete observable output
// (IDs, severities, messages, ordering, scores) of the analysis entry points.
// Regenerate deliberately with UPDATE_GOLDEN=1 after an intended change.
func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "golden", name+".json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with UPDATE_GOLDEN=1 to create): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from golden %s\n--- got ---\n%s", name, path, got)
	}
}

// outsideGit keeps git from discovering a repository above a temp directory.
func outsideGit(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
}

func polyglotFixture(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		// Python
		"pkg/__init__.py":       "from .core import run\n",
		"pkg/core.py":           "# comment if for\ndef run(x):\n    if x and x > 1:\n        return 1\n    elif x:\n        return 2\n    while x:\n        x -= 1\n    try:\n        pass\n    except ValueError:\n        pass\n    for i in range(3):\n        pass\n    return 'if for while'\n",
		"pkg/orphan.py":         "def lonely():\n    return 1\n",
		"pkg/perf_benchmark.py": "def bench():\n    return 1\n",
		"tests/test_core.py":    "import time\nfrom pkg import core\n\n@pytest.mark.skip\ndef test_skipped():\n    assert core.run(1) == 1\n\ndef test_wait():\n    time.sleep(1)\n    # time.sleep(2)\n    pytest.skip('x')\n    self.assertEqual(1, 1)\n",
		"pkg/util_test.py":      "@unittest.skip('later')\ndef test_util():\n    with pytest.raises(ValueError):\n        pass\n",
		"conftest.py":           "import pytest\n",
		// TypeScript / JavaScript
		"web/src/app.ts":            "export function app(a: number, b: number) {\n  if (a && b || a > 2) {\n    switch (a) {\n      case 1:\n        break;\n    }\n  }\n  try { a++; } catch (e) { b++; }\n  while (a < 0) { a++; }\n  const s = \"if (x) { for }\";\n  return a;\n}\n",
		"web/src/app.test.ts":       "import { app } from './app';\n\ndescribe('app', () => {\n  it.only('focused', () => { expect(app(1, 2)).toBe(1); });\n  it.skip('skipped', () => {});\n  xit('x', () => {});\n  fdescribe('fd', () => {});\n  it('waits', () => { setTimeout(() => {}, 10); });\n  const text = `multi\n  it.only( inside template\n  `;\n  test('str', () => { const s = '.only('; assert.ok(s); });\n});\n",
		"web/src/widget/index.ts":   "export const widget = () => 1;\n",
		"web/__tests__/widget.js":   "const widget = require('../src/widget');\nxdescribe('w', () => { fit('f', () => {}); });\n",
		"web/src/util.spec.tsx":     "it ('spaced', () => { expect(1).toEqual(1); });\n",
		"web/src/util.tsx":          "export const util = (a: boolean) => (a ? 1 : 2);\n",
		"web/vite.config.ts":        "export default {};\n",
		"web/eslint.custom.js":      "module.exports = {};\n",
		"web/src/types.d.ts":        "declare const x: number;\n",
		"web/node_modules/dep/i.js": "module.exports = 1;\n",
		// Go
		"svc/go.mod":       "module example.com/svc\n",
		"svc/svc.go":       "package svc\n\n// Run does things.\nfunc Run(a, b int) int {\n\tif a > 0 && b > 0 {\n\t\treturn a\n\t}\n\tfor i := 0; i < b; i++ {\n\t\ta++\n\t}\n\tswitch a {\n\tcase 1:\n\t\treturn 1\n\t}\n\tselect {\n\tdefault:\n\t}\n\t/* block if */\n\treturn 0\n}\n",
		"svc/decl.go":      "package svc\n\n/* only\n declarations */\ntype T struct{ A int }\n\nconst C = 1\n",
		"svc/svc_test.go":  "package svc\n\nimport (\n\t\"os\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestRun(t *testing.T) {\n\tif os.Getenv(\"CI\") == \"\" {\n\t\tt.Skip(\"guarded\")\n\t}\n\ttime.Sleep(time.Millisecond)\n\tif Run(1, 1) != 1 {\n\t\tt.Fatalf(\"bad\")\n\t}\n}\n\nfunc TestOff(t *testing.T) {\n\tt.Skipf(\"off %d\", 1)\n\tt.SkipNow()\n\tt.Error(\"x\")\n}\n",
		"svc/docs/note.go": "package docs\n",
		// Rust
		"rs/src/lib.rs":   "pub fn add(a: i32, b: i32) -> i32 {\n    if a > 0 { a } else { b }\n}\n\npub fn pick(a: i32) -> i32 {\n    match a { 1 => 1, _ => 0 }\n}\n\n#[cfg(test)]\nmod tests {\n    #[test]\n    fn adds() { assert_eq!(super::add(1, 2), 1); }\n}\n",
		"rs/src/decl.rs":  "pub struct Only { pub a: i32 }\n",
		"rs/src/plain.rs": "pub fn plain() -> i32 { while false {} 1 }\n",
		"rs/tests/it.rs":  "use rs::plain;\n\n#[test]\n#[ignore]\nfn slow() {\n    std::thread::sleep(std::time::Duration::from_millis(1));\n    assert!(true);\n}\n\n#[test]\n#[should_panic]\nfn panics() { assert_ne!(1, 2); }\n",
		"rs/benches/b.rs": "fn main() {}\n",
		"rs/build.rs":     "fn main() {}\n",
		// C#
		"cs/Svc.cs":         "public class Svc {\n  public int Run(int a) { if (a > 0 || a < -1) { return 1; } try { } catch { } return 0; }\n}\n",
		"cs/Lonely.cs":      "public class Lonely { public int A() { return 1; } }\n",
		"cs/SvcTests.cs":    "public class SvcTests {\n  [Fact]\n  public void Runs() { Assert.Equal(1, new Svc().Run(1)); }\n  [Fact(Skip = \"later\")]\n  public void Later() { Thread.Sleep(5); }\n  [Test]\n  [Ignore(\"x\")]\n  public async Task Waits() { await Task.Delay(5); x.Should().Be(1); }\n  [Theory(Skip=\"y\")]\n  public void Y() { }\n}\n",
		"cs/test/Helper.cs": "using Svc;\npublic class Helper { [TestMethod] public void M() { } }\n",
		// Java / Kotlin
		"jv/src/main/java/a/Svc.java":          "package a;\npublic class Svc {\n  public int run(int a) { if (a > 0) { return 1; } switch (a) { case 2: return 2; } return 0; }\n}\n",
		"jv/src/main/java/a/Peer.java":         "package a;\npublic class Peer { int v() { return 1; } }\n",
		"jv/src/main/java/b/Far.kt":            "package b\nfun far(): Int { return 1 }\n",
		"jv/src/main/java/a/package-info.java": "package a;\n",
		"jv/build.gradle.kts":                  "plugins { }\n",
		"jv/src/test/java/a/SvcTest.java":      "package a;\nimport org.junit.jupiter.api.Test;\npublic class SvcTest {\n  @Test\n  @Disabled\n  void runs() throws Exception { Thread.sleep(5); assertThat(new Svc().run(1)).isEqualTo(1); }\n  @Test\n  @Ignore\n  void other() { verify(mock); Assert.assertTrue(true); }\n}\n",
		"jv/tests/FarTests.kt":                 "import b.Far\nclass FarTests { @Test fun t() { assert(far() == 1) } }\n",
		// Ignored inputs
		"docs/example.py": "def ignored():\n    pass\n",
		"bin.go":          "package x\x00\n",
	}
	for rel, content := range files {
		mkFile(t, root, rel, content)
	}
	var large strings.Builder
	large.WriteString("package svc\n\nimport \"testing\"\n\nfunc TestLarge(t *testing.T) {\n")
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&large, "\t_ = %d\n", i)
	}
	large.WriteString("}\n")
	mkFile(t, root, "svc/large_test.go", large.String())
	return root
}

func TestCharacterizeProjectScan(t *testing.T) {
	root := polyglotFixture(t)
	static, stats, index, ok := scanProjectIndex(root)
	if !ok {
		t.Fatal("scan failed")
	}
	if index.rootAbs != root {
		t.Errorf("rootAbs = %q, want %q", index.rootAbs, root)
	}
	assertGolden(t, "scan_static", static)
	assertGolden(t, "scan_stats", stats)
	assertGolden(t, "scan_index", map[string][]string{"files": index.files, "goMods": index.goMods})

	if _, _, ok := scanProject(""); ok {
		t.Error("empty root must not scan")
	}
	if _, _, ok := scanProject(filepath.Join(root, "bin.go")); ok {
		t.Error("file root must not scan")
	}
	if _, _, ok := scanProject(filepath.Join(root, "missing")); ok {
		t.Error("missing root must not scan")
	}
}

func richReport() *model.Report {
	cases := []model.TestCase{
		{Name: "ok-1", Status: model.StatusPassed, DurationMs: 10},
		{Name: "ok-2", Status: model.StatusPassed, DurationMs: 12},
		{Name: "ok-3", Status: model.StatusPassed, DurationMs: 11},
		{Name: "slow", Status: model.StatusPassed, DurationMs: 5000},
		{Name: "bad", Status: model.StatusFailed, DurationMs: 20},
		{Name: "boom", Status: model.StatusError, DurationMs: 0},
		{Name: "skip-1", Status: model.StatusSkipped},
		{Name: "skip-2", Status: model.StatusSkipped},
		{Name: "skip-3", Status: model.StatusSkipped},
	}
	return &model.Report{
		GeneratedAt: time.Unix(1000, 0).UTC(),
		Test:        model.TestReport{Suites: []model.TestSuite{{Name: "suite", Language: "go", Cases: cases}}},
		Coverage: model.CoverageReport{Files: []model.FileCoverage{
			{Path: "svc/svc.go", Language: "go", Lines: model.Metric{Covered: 10, Total: 100}, Branches: model.Metric{Covered: 1, Total: 10}},
			{Path: "pkg/core.py", Language: "python", Lines: model.Metric{Covered: 70, Total: 100}},
			{Path: "web/src/app.ts", Language: "typescript", Lines: model.Metric{Covered: 90, Total: 100}},
			{Path: "cs/Svc.cs", Language: "csharp", Lines: model.Metric{Covered: 40, Total: 100}},
			{Path: "full.go", Language: "go", Lines: model.Metric{Covered: 5, Total: 5}},
			{Path: "empty.go", Language: "go"},
		}},
	}
}

func TestCharacterizeEvaluate(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		r := &model.Report{}
		r.Normalize()
		Evaluate(r, "")
		assertGolden(t, "evaluate_empty", r.Quality)
	})
	t.Run("all-skipped", func(t *testing.T) {
		r := &model.Report{Test: model.TestReport{Suites: []model.TestSuite{{Name: "s", Language: "go", Cases: []model.TestCase{{Name: "a", Status: model.StatusSkipped}, {Name: "b", Status: model.StatusSkipped}}}}}}
		r.Normalize()
		Evaluate(r, "")
		assertGolden(t, "evaluate_all_skipped", r.Quality)
	})
	t.Run("healthy", func(t *testing.T) {
		var cases []model.TestCase
		for i := 0; i < 12; i++ {
			cases = append(cases, model.TestCase{Name: fmt.Sprintf("t%d", i), Status: model.StatusPassed, DurationMs: 5})
		}
		r := &model.Report{
			Test:     model.TestReport{Suites: []model.TestSuite{{Name: "s", Language: "go", Cases: cases}}},
			Coverage: model.CoverageReport{Files: []model.FileCoverage{{Path: "a.go", Language: "go", Lines: model.Metric{Covered: 95, Total: 100}, Branches: model.Metric{Covered: 9, Total: 10}}}},
		}
		r.Normalize()
		Evaluate(r, "")
		assertGolden(t, "evaluate_healthy", r.Quality)
	})
	t.Run("rich-stored-static", func(t *testing.T) {
		r := richReport()
		r.Quality.Static = model.StaticAnalysis{
			SourceFiles: 4, TestFiles: 0, SourceLines: 400, TestLines: 20, TestToSourceRatio: 0.05, UnmappedSources: 2,
			Smells: []model.StaticSmell{
				{Rule: "focused-test", Severity: "high", Path: "a.test.ts", Line: 1},
				{Rule: "disabled-test", Severity: "medium", Path: "a.test.ts", Line: 2},
				{Rule: "disabled-test", Severity: "medium", Path: "a.test.ts", Line: 3},
				{Rule: "hard-wait", Severity: "medium", Path: "a.test.ts", Line: 4},
				{Rule: "large-test-file", Severity: "low", Path: "b_test.go", Line: 1},
				{Rule: "unknown-rule", Severity: "low", Path: "b_test.go", Line: 2},
			},
			TestMappings: []model.TestMapping{
				{SourcePath: "a.ts", Language: "typescript"},
				{SourcePath: "b.go", Language: "go", TestPaths: []string{"b_test.go"}, TestFuncCount: 6, AssertionCount: 0},
				{SourcePath: "c.go", Language: "go", TestPaths: []string{"c_test.go"}, TestFuncCount: 6, AssertionCount: 4},
			},
		}
		r.Quality.Findings = []model.QualityFinding{
			{ID: "REG-001", Severity: "critical", Title: "kept regression"},
			{ID: "FLAKY-001", Severity: "medium", Title: "kept flaky"},
			{ID: "TREND-002", Severity: "medium", Title: "kept trend"},
			{ID: "CHG-003", Severity: "medium", Title: "kept change"},
			{ID: "COV-999", Severity: "low", Title: "dropped stale"},
		}
		r.Normalize()
		Evaluate(r, "")
		assertGolden(t, "evaluate_rich", r.Quality)
		if len(r.Languages) != 0 {
			t.Errorf("languages = %v, want none without inventory", r.Languages)
		}
	})
	t.Run("no-tests-with-sources", func(t *testing.T) {
		r := &model.Report{}
		r.Quality.Static = model.StaticAnalysis{SourceFiles: 3, SourceLines: 50, Inventory: []model.LanguageInventory{{Language: "rust", SourceFiles: 1}, {Language: "go", SourceFiles: 2}, {Language: "java"}}}
		r.Normalize()
		Evaluate(r, "")
		assertGolden(t, "evaluate_no_tests", r.Quality)
		if got := strings.Join(r.Languages, ","); got != "go,rust" {
			t.Errorf("languages = %q, want go,rust", got)
		}
	})
	t.Run("scanned-root", func(t *testing.T) {
		root := polyglotFixture(t)
		outsideGit(t, root)
		r := richReport()
		r.Normalize()
		Evaluate(r, root)
		assertGolden(t, "evaluate_scanned", r.Quality)
		assertGolden(t, "evaluate_scanned_relpaths", relPaths(r))
		if r.Risk != nil {
			t.Errorf("risk = %+v, want nil outside git", r.Risk)
		}
		if got := strings.Join(r.Languages, ","); got != "csharp,go,java,python,rust,typescript" {
			t.Errorf("languages = %q", got)
		}
	})
}

func TestCharacterizeEvaluateWithGitRisk(t *testing.T) {
	root, _ := committedRepo(t)
	big := "package p\n\nfunc Big(a int) int {\n" + strings.Repeat("\tif a > 0 && a < 9 {\n\t\ta++\n\t}\n", 30) + "\treturn a\n}\n"
	mkFile(t, root, "big.go", big)
	mkFile(t, root, "small.go", "package p\n\nfunc Small() int { return 1 }\n")
	mkFile(t, root, "sub/other.go", "package sub\n\nfunc Other() int { return 1 }\n")
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "c2")
	for i := 0; i < 3; i++ {
		mkFile(t, root, "big.go", big+fmt.Sprintf("// rev %d\n", i))
		gitRun(t, root, "commit", "-qam", fmt.Sprintf("big %d", i))
	}
	r := &model.Report{
		Test: model.TestReport{Suites: []model.TestSuite{{Name: "s", Language: "go", Cases: []model.TestCase{{Name: "a", Status: model.StatusPassed, DurationMs: 1}}}}},
		Coverage: model.CoverageReport{Files: []model.FileCoverage{
			{Path: "a.go", Language: "go", Lines: model.Metric{Covered: 9, Total: 10}},
			{Path: "small.go", Language: "go", Lines: model.Metric{Covered: 1, Total: 1}},
		}},
	}
	r.Normalize()
	Evaluate(r, root)
	assertGolden(t, "evaluate_git_risk", map[string]any{"quality": r.Quality, "risk": r.Risk})
	if !hasFinding(r.Quality.Findings, "RISK-001") {
		t.Errorf("want RISK-001, findings = %+v", r.Quality.Findings)
	}
	for _, f := range r.Quality.Findings {
		if f.ID == "STATIC-007" && f.Severity != "high" {
			t.Errorf("STATIC-007 severity = %s, want high when an unmapped file is a top risk", f.Severity)
		}
	}
}

func TestCharacterizeRiskFindings(t *testing.T) {
	if got := riskFindings(&model.Report{}); got != nil {
		t.Errorf("nil risk -> %+v", got)
	}
	if got := riskFindings(&model.Report{Risk: &model.RiskAnalysis{}}); got != nil {
		t.Errorf("empty risk -> %+v", got)
	}
	low := &model.Report{Risk: &model.RiskAnalysis{Files: []model.RiskFile{{Path: "a.go", RiskScore: 0.59}}}}
	if got := riskFindings(low); got != nil {
		t.Errorf("below threshold -> %+v", got)
	}
	high := &model.Report{Risk: &model.RiskAnalysis{Files: []model.RiskFile{
		{Path: "a.go", RiskScore: 0.9, Churn: 7, Complexity: 120, CoveragePct: 12.5},
		{Path: "b.go", RiskScore: 0.6},
		{Path: "c.go", RiskScore: 0.2},
	}}}
	assertGolden(t, "risk_findings", riskFindings(high))
}

func compareReport(at int64, statuses map[string]string, lines, branches [2]int, durationMs float64) *model.Report {
	names := make([]string, 0, len(statuses))
	for name := range statuses {
		names = append(names, name)
	}
	sort.Strings(names)
	var cases []model.TestCase
	for _, name := range names {
		cases = append(cases, model.TestCase{Name: name, Classname: "C", Status: statuses[name], DurationMs: durationMs / float64(len(statuses))})
	}
	r := &model.Report{
		GeneratedAt: time.Unix(at, 0).UTC(),
		Test:        model.TestReport{Suites: []model.TestSuite{{Name: "suite", Language: "go", Cases: cases}}},
		Coverage: model.CoverageReport{Files: []model.FileCoverage{
			{Path: "./a.go", Language: "go", Lines: model.Metric{Covered: lines[0], Total: lines[1]}, Branches: model.Metric{Covered: branches[0], Total: branches[1]}},
			{Path: "stable.go", Language: "go", Lines: model.Metric{Covered: 50, Total: 100}},
		}},
	}
	r.Normalize()
	Evaluate(r, "")
	return r
}

func TestCharacterizeCompare(t *testing.T) {
	baseline := compareReport(100, map[string]string{"a": model.StatusPassed, "b": model.StatusPassed, "c": model.StatusFailed, "d": model.StatusError, "gone": model.StatusFailed, "z": model.StatusPassed},
		[2]int{95, 100}, [2]int{9, 10}, 1000)
	current := compareReport(200, map[string]string{"a": model.StatusFailed, "b": model.StatusError, "c": model.StatusPassed, "d": model.StatusSkipped, "fresh": model.StatusFailed, "z": model.StatusPassed},
		[2]int{40, 100}, [2]int{2, 10}, 9000)
	current.Coverage.Files[0].Path = "a.go" // "./a.go" and "a.go" are the same file
	current.Quality.Findings = append(current.Quality.Findings, model.QualityFinding{ID: "REG-999", Severity: "low", Title: "stale"})
	Compare(current, baseline)
	Compare(current, baseline) // idempotent: previous REG findings are replaced
	assertGolden(t, "compare_regressed", current.Quality)

	improved := compareReport(300, map[string]string{"a": model.StatusPassed}, [2]int{99, 100}, [2]int{10, 10}, 100)
	steady := compareReport(250, map[string]string{"a": model.StatusPassed}, [2]int{90, 100}, [2]int{9, 10}, 100)
	Compare(improved, steady)
	assertGolden(t, "compare_improved", improved.Quality.Comparison)
	if improved.Quality.Comparison.Regressed {
		t.Error("improvement must not be flagged as regression")
	}
}

func TestCharacterizeComparisonRegressedAndFindings(t *testing.T) {
	withBranches := &model.Report{Coverage: model.CoverageReport{Summary: model.CoverageSummary{Branches: model.Metric{Total: 10}}}}
	noBranches := &model.Report{}
	cases := []struct {
		name              string
		c                 model.QualityComparison
		current, baseline *model.Report
		want              bool
		ids               string
	}{
		{"clean", model.QualityComparison{}, withBranches, withBranches, false, ""},
		{"new failure", model.QualityComparison{NewFailures: []model.TestChange{{Name: "x"}}}, noBranches, noBranches, true, "REG-001"},
		{"score -5", model.QualityComparison{Score: model.IntDelta{Before: 90, After: 85, Delta: -5}}, noBranches, noBranches, true, "REG-003:medium"},
		{"score -10", model.QualityComparison{Score: model.IntDelta{Delta: -10}}, noBranches, noBranches, true, "REG-003:high"},
		{"score -4", model.QualityComparison{Score: model.IntDelta{Delta: -4}}, noBranches, noBranches, false, ""},
		{"lines -1", model.QualityComparison{LineCoveragePct: model.FloatDelta{Delta: -1}}, noBranches, noBranches, true, "REG-002:medium"},
		{"lines -5", model.QualityComparison{LineCoveragePct: model.FloatDelta{Delta: -5}}, noBranches, noBranches, true, "REG-002:high"},
		{"duration", model.QualityComparison{DurationMs: model.FloatDelta{Before: 1000, After: 2500, Delta: 1500}}, noBranches, noBranches, true, "REG-004:medium"},
		{"duration small ratio", model.QualityComparison{DurationMs: model.FloatDelta{Before: 10000, After: 11000, Delta: 1000}}, noBranches, noBranches, false, ""},
		{"duration no baseline", model.QualityComparison{DurationMs: model.FloatDelta{Before: 0, After: 5000, Delta: 5000}}, noBranches, noBranches, false, ""},
		{"branches -2", model.QualityComparison{BranchCoveragePct: model.FloatDelta{Delta: -2}}, withBranches, withBranches, true, "REG-006:medium"},
		{"branches -10", model.QualityComparison{BranchCoveragePct: model.FloatDelta{Delta: -10}}, withBranches, withBranches, true, "REG-006:high"},
		{"branches unmeasured now", model.QualityComparison{BranchCoveragePct: model.FloatDelta{Delta: -50}}, noBranches, withBranches, false, ""},
		{"branches unmeasured before", model.QualityComparison{BranchCoveragePct: model.FloatDelta{Delta: -50}}, withBranches, noBranches, false, ""},
		{"file regression -5", model.QualityComparison{CoverageRegressions: []model.CoverageChange{{DeltaPct: -1}, {DeltaPct: -5}}}, noBranches, noBranches, true, "REG-005:medium"},
		{"file regression -4", model.QualityComparison{CoverageRegressions: []model.CoverageChange{{DeltaPct: -4}}}, noBranches, noBranches, false, "REG-005:medium"},
		{"file regression with overall drop", model.QualityComparison{LineCoveragePct: model.FloatDelta{Delta: -1}, CoverageRegressions: []model.CoverageChange{{DeltaPct: -1}}}, noBranches, noBranches, true, "REG-002:medium"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := comparisonRegressed(&tc.c, tc.current, tc.baseline); got != tc.want {
				t.Errorf("regressed = %v, want %v", got, tc.want)
			}
			var ids []string
			for _, f := range comparisonFindings(&tc.c, tc.current, tc.baseline) {
				if f.Category != "regression" {
					t.Errorf("category = %q", f.Category)
				}
				id := f.ID
				if id != "REG-001" {
					id += ":" + f.Severity
				} else if f.Severity != "critical" {
					t.Errorf("REG-001 severity = %s", f.Severity)
				}
				ids = append(ids, id)
			}
			if got := strings.Join(ids, ","); got != tc.ids {
				t.Errorf("findings = %q, want %q", got, tc.ids)
			}
		})
	}
}

func TestCharacterizeSortTestChangesAndCoverageCap(t *testing.T) {
	changes := []model.TestChange{
		{Language: "go", Suite: "s", Classname: "B", Name: "a"},
		{Language: "go", Suite: "s", Classname: "A", Name: "b"},
		{Language: "go", Suite: "r", Classname: "Z", Name: "z"},
		{Language: "c", Suite: "z", Classname: "Z", Name: "z"},
		{Language: "go", Suite: "s", Classname: "A", Name: "a"},
	}
	sortTestChanges(changes)
	var got []string
	for _, c := range changes {
		got = append(got, c.Language+"/"+c.Suite+"/"+c.Classname+"/"+c.Name)
	}
	if want := "c/z/Z/z go/r/Z/z go/s/A/a go/s/A/b go/s/B/a"; strings.Join(got, " ") != want {
		t.Errorf("order = %v, want %s", got, want)
	}

	baseline, current := &model.Report{}, &model.Report{}
	for i := 0; i < 60; i++ {
		before, after := 50, 50+(i-29)
		if i >= 58 {
			after = 50 // unchanged files are not reported
		}
		baseline.Coverage.Files = append(baseline.Coverage.Files, model.FileCoverage{Path: fmt.Sprintf("f%02d.go", i), Lines: model.Metric{Covered: before, Total: 100, Pct: float64(before)}})
		current.Coverage.Files = append(current.Coverage.Files, model.FileCoverage{Path: fmt.Sprintf(".\\f%02d.go", i), Lines: model.Metric{Covered: after, Total: 100, Pct: float64(after)}})
	}
	current.Coverage.Files = append(current.Coverage.Files, model.FileCoverage{Path: "new.go", Lines: model.Metric{Covered: 1, Total: 2, Pct: 50}})
	regressions, improvements := compareCoverage(current, baseline)
	if len(regressions) != 25 || len(improvements) != 25 {
		t.Fatalf("caps: %d regressions, %d improvements, want 25 each", len(regressions), len(improvements))
	}
	if regressions[0].DeltaPct != -29 || regressions[24].DeltaPct != -5 {
		t.Errorf("regressions span %v..%v", regressions[0].DeltaPct, regressions[24].DeltaPct)
	}
	if improvements[0].DeltaPct != 28 || improvements[24].DeltaPct != 4 {
		t.Errorf("improvements span %v..%v", improvements[0].DeltaPct, improvements[24].DeltaPct)
	}
}

func historyRun(at int64, score int, coveragePct float64, tests int, durationMs float64, status string) *model.Report {
	cases := []model.TestCase{{Name: "wobbly", Classname: "C", Status: status}, {Name: "sleepy", Status: model.StatusSkipped}}
	for i := 0; i < tests-2; i++ {
		cases = append(cases, model.TestCase{Name: fmt.Sprintf("t%d", i), Status: model.StatusPassed})
	}
	r := &model.Report{
		GeneratedAt: time.Unix(at, 0).UTC(),
		Test:        model.TestReport{Suites: []model.TestSuite{{Name: "suite", Language: "go", Cases: cases}}},
	}
	r.Normalize()
	r.Test.Summary.DurationMs = durationMs
	r.Coverage.Summary.Lines = model.Metric{Covered: int(coveragePct), Total: 100, Pct: coveragePct}
	r.Quality.Score = score
	return r
}

func TestCharacterizeHistory(t *testing.T) {
	runs := []*model.Report{
		historyRun(300, 80, 80, 28, 3000, model.StatusFailed),
		historyRun(100, 90, 90, 40, 1000, model.StatusPassed),
		nil,
		historyRun(200, 85, 86, 40, 2000, model.StatusError),
		historyRun(200, 85, 86, 40, 2000, model.StatusError), // duplicate observation
	}
	current := historyRun(400, 70, 70, 20, 5000, model.StatusPassed)
	current.Quality.Findings = []model.QualityFinding{
		{ID: "FLAKY-009", Severity: "low", Title: "stale"},
		{ID: "TREND-009", Severity: "low", Title: "stale"},
		{ID: "TEST-003", Severity: "high", Title: "kept"},
	}
	AnalyzeHistory(current, append(runs, current))
	assertGolden(t, "history_declining", current.Quality)

	single := historyRun(100, 90, 90, 10, 100, model.StatusPassed)
	AnalyzeHistory(single, nil)
	assertGolden(t, "history_single", single.Quality.History)
	if len(single.Quality.Findings) != 0 {
		t.Errorf("single run findings = %+v", single.Quality.Findings)
	}
	if got := trendMetric(nil, 1); got.Direction != "stable" {
		t.Errorf("empty trend = %+v", got)
	}
	if got := historyFindings(nil); got != nil {
		t.Errorf("nil history findings = %+v", got)
	}

	// One failure in three observations: a medium flaky candidate.
	mild := historyRun(400, 90, 90, 10, 100, model.StatusPassed)
	AnalyzeHistory(mild, []*model.Report{
		historyRun(100, 90, 90, 10, 100, model.StatusPassed),
		historyRun(200, 90, 90, 10, 100, model.StatusPassed),
		historyRun(300, 90, 90, 10, 100, model.StatusFailed),
	})
	assertGolden(t, "history_mild_flaky", mild.Quality)
}

func TestCharacterizeFlakyOrderingAndCaps(t *testing.T) {
	var runs []*model.Report
	for run := 0; run < 14; run++ {
		var cases []model.TestCase
		for i := 0; i < 55; i++ {
			status := model.StatusPassed
			if run%(i%4+2) == 0 {
				status = model.StatusFailed
			}
			cases = append(cases, model.TestCase{Name: fmt.Sprintf("t%02d", i), Status: status})
		}
		runs = append(runs, &model.Report{GeneratedAt: time.Unix(int64(run), 0).UTC(), Test: model.TestReport{Suites: []model.TestSuite{{Name: "s", Language: "go", Cases: cases}}}})
	}
	assertGolden(t, "flaky_ordering", flakyTests(runs))
}

func TestCharacterizeChangeFindings(t *testing.T) {
	changed := map[string][]int{
		"./svc/a.go":         {3, 3, 1, 2, 0, -4, 9},
		"svc/b.go":           {1, 2},
		"svc/a_test.go":      {1},
		"README.md":          {1, 2, 3},
		"node_modules/x.js":  {1},
		"svc/empty.go":       {0, -1},
		"web/app.ts":         {1, 2, 3, 4},
		"deep/c.go":          {1},
		"svc/unmatched.go":   {5},
		"lib/big.py":         nil,
		"lib/generated/z.py": {1},
	}
	for i := 1; i <= 520; i++ {
		changed["lib/big.py"] = append(changed["lib/big.py"], i)
	}
	bigHits := make([]model.LineHit, 0, 520)
	for i := 1; i <= 520; i++ {
		bigHits = append(bigHits, model.LineHit{Line: i, Hits: i % 5 / 4})
	}
	current := &model.Report{Coverage: model.CoverageReport{Files: []model.FileCoverage{
		{Path: "svc/a.go", Language: "go", LineHits: []model.LineHit{{Line: 1, Hits: 2}, {Line: 2, Hits: 0}, {Line: 3, Hits: -1}}},
		{Path: "example.com/m/svc/b.go", Language: "go", LineHits: []model.LineHit{{Line: 1, Hits: 1}, {Line: 2, Hits: 1}}},
		{Path: "app.ts", Language: "typescript", LineHits: []model.LineHit{{Line: 1, Hits: 0}}},
		{Path: "x/c.go", Language: "go", LineHits: []model.LineHit{{Line: 1, Hits: 1}}},
		{Path: "y/c.go", Language: "go", LineHits: []model.LineHit{{Line: 1, Hits: 1}}},
		{Path: "svc/unmatched.go", Language: "go"},
		{Path: "lib/big.py", Language: "python", LineHits: bigHits},
	}}}
	current.Quality.Findings = []model.QualityFinding{{ID: "CHG-009", Severity: "low", Title: "stale"}, {ID: "TEST-003", Severity: "high", Title: "kept"}}
	current.Quality.Score = 85
	AnalyzeChanges(current, "main", changed)
	assertGolden(t, "changes_mixed", current.Quality)

	covered := &model.Report{Coverage: model.CoverageReport{Files: []model.FileCoverage{{Path: "a.go", LineHits: []model.LineHit{{Line: 1, Hits: 1}, {Line: 2, Hits: 0}, {Line: 3, Hits: 1}, {Line: 4, Hits: 1}}}}}}
	AnalyzeChanges(covered, "main", map[string][]int{"a.go": {1, 2, 3, 4}})
	assertGolden(t, "changes_medium", covered.Quality)
}

func TestCharacterizeAnalyzeGitChanges(t *testing.T) {
	root, _ := committedRepo(t)
	mkFile(t, root, "a.go", goBody+"\nfunc G() int { return 2 }\n")
	mkFile(t, root, "new.go", "package p\n\nfunc N() int {\n\treturn 1\n}")
	mkFile(t, root, "types.go", "package p\n\ntype T struct{}\n")
	mkFile(t, root, "new_test.go", "package p\n")
	mkFile(t, root, "notes.txt", "hello\n")
	mkFile(t, root, "docs/ignored.go", "package docs\n")
	current := &model.Report{Root: "/nonexistent", Coverage: model.CoverageReport{Files: []model.FileCoverage{
		{Path: "a.go", Language: "go", LineHits: []model.LineHit{{Line: 10, Hits: 0}}},
	}}}
	if err := AnalyzeGitChanges(current, root, "HEAD"); err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "git_changes", current.Quality.Changes)
	if !hasFinding(current.Quality.Findings, "CHG-001") || !hasFinding(current.Quality.Findings, "CHG-002") {
		t.Errorf("findings = %+v", current.Quality.Findings)
	}

	if err := AnalyzeGitChanges(current, root, "  "); err == nil || err.Error() != "empty Git diff base" {
		t.Errorf("empty base error = %v", err)
	}
	err := AnalyzeGitChanges(current, root, "no-such-ref")
	if err == nil || !strings.HasPrefix(err.Error(), `resolve Git base "no-such-ref": `) {
		t.Errorf("bad base error = %v", err)
	}
}

func TestCharacterizeGitChangedLinesRejectsIrregularUntrackedSource(t *testing.T) {
	root, head := committedRepo(t)
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	mkFile(t, root, "sub/empty.go", "")
	mkFile(t, root, "sub/crlf.go", "package sub\r\nvar A = 1\r\n")
	changed, err := GitChangedLines(root, head)
	if err != nil {
		t.Fatal(err)
	}
	if got := changed["sub/empty.go"]; len(got) != 0 {
		t.Errorf("empty untracked file lines = %v", got)
	}
	if got := changed["sub/crlf.go"]; len(got) != 2 {
		t.Errorf("crlf file lines = %v", got)
	}
}

func TestCharacterizeCoverageExpected(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"decl.go":          "package p\n\ntype T struct{}\n",
		"fn.go":            "package p\n\nfunc F() {}\n",
		"closure.go":       "package p\n\nvar F = func() {}\n",
		"commented.go":     "package p\n\n// func F() {}\n/* func G() {} */\n/*\nfunc H() {}\n*/\nvar X = 1\n",
		"after_block.go":   "package p\n\n/* doc */ func F() {}\n",
		"after_multi.go":   "package p\n\n/*\n doc\n*/ func F() {}\n",
		"decl.rs":          "pub struct S;\n",
		"fn.rs":            "fn main() {}\n",
		"pubfn.rs":         "impl S {\n    pub fn go(&self) {}\n}\n",
		"commented.rs":     "// fn x() {}\n/* pub fn y() {} */\npub struct S;\n",
		"decl.py":          "X = 1\n",
		"other_windows.go": "package p\n\nfunc W() {}\n",
		"tagged.go":        "//go:build never_set_tag\n\npackage p\n\nfunc W() {}\n",
	}
	for rel, content := range files {
		mkFile(t, root, rel, content)
	}
	cases := []struct {
		root, path, language string
		want                 bool
	}{
		{root, "decl.go", "go", false},
		{root, "fn.go", "go", true},
		{root, "closure.go", "go", true},
		{root, "commented.go", "go", false},
		{root, "after_block.go", "go", true},
		{root, "after_multi.go", "go", true},
		{root, "./fn.go", "go", true},
		{root, "decl.rs", "rust", false},
		{root, "fn.rs", "rust", true},
		{root, "pubfn.rs", "rust", true},
		{root, "commented.rs", "rust", false},
		{root, "decl.py", "python", true},
		{root, "missing.go", "go", true},
		{root, "../escape.go", "go", true},
		{"", "decl.go", "go", true},
		{root, "tagged.go", "go", false},
	}
	for _, tc := range cases {
		if got := coverageExpected(tc.root, tc.path, tc.language); got != tc.want {
			t.Errorf("coverageExpected(%q, %s) = %v, want %v", tc.path, tc.language, got, tc.want)
		}
	}
}

func TestCharacterizeLexicalClassifiers(t *testing.T) {
	testFiles := []struct {
		path, language string
		want           bool
	}{
		{"conftest.py", "python", true}, {"test_a.py", "python", true}, {"a_test.py", "python", true}, {"x/tests/a.py", "python", true}, {"test/a.py", "python", true}, {"a.py", "python", false}, {"contest.py", "python", false},
		{"a.test.ts", "typescript", true}, {"a.spec.js", "typescript", true}, {"__tests__/a.js", "typescript", true}, {"tests/a.ts", "typescript", true}, {"x/test/a.ts", "typescript", true}, {"a.ts", "typescript", false}, {"latest/a.ts", "typescript", false},
		{"a_test.go", "go", true}, {"A_TEST.GO", "go", true}, {"tests/a.go", "go", false},
		{"tests/a.rs", "rust", true}, {"x/benches/a.rs", "rust", true}, {"src/a_test.rs", "rust", false},
		{"SvcTest.cs", "csharp", true}, {"SvcTests.cs", "csharp", true}, {"tests/Svc.cs", "csharp", true}, {"test/Svc.cs", "csharp", true}, {"Svc.cs", "csharp", false},
		{"SvcTest.java", "java", true}, {"SvcTests.kt", "java", true}, {"src/test/Svc.java", "java", true}, {"tests/Svc.java", "java", true}, {"test/Svc.java", "java", false}, {"Svc.java", "java", false},
		{"a_test.rb", "ruby", false}, {"a_test.go", "", false},
	}
	for _, tc := range testFiles {
		if got := isTestFile(tc.path, tc.language); got != tc.want {
			t.Errorf("isTestFile(%q, %q) = %v, want %v", tc.path, tc.language, got, tc.want)
		}
	}

	type lineCase struct {
		line, language string
		want           bool
	}
	disabled := []lineCase{
		{"@pytest.mark.skip", "python", true}, {"@unittest.skip", "python", true}, {"pytest.skip(", "python", true}, {"skip", "python", false},
		{"it.skip(", "typescript", true}, {"it.skip (", "typescript", true}, {"xdescribe(", "typescript", true}, {"xdescribe (", "typescript", true}, {"xit(", "typescript", true}, {"xit (", "typescript", true}, {"it(", "typescript", false},
		{"t.Skip(", "go", true}, {"t.Skipf(", "go", true}, {"t.SkipNow(", "go", true}, {"Skip(", "go", false},
		{"#[ignore]", "rust", true}, {"#[ignore = \"x\"]", "rust", true}, {"ignore", "rust", false},
		{"[Ignore]", "csharp", true}, {"Skip = ", "csharp", true}, {"Skip=", "csharp", true}, {"Skip", "csharp", false},
		{"@Disabled", "java", true}, {"@Ignore", "java", true}, {"Disabled", "java", false},
		{"@Disabled", "ruby", false}, {".skip(", "go", false},
	}
	for _, tc := range disabled {
		if got := disabledTestLine(tc.line, tc.language); got != tc.want {
			t.Errorf("disabledTestLine(%q, %q) = %v, want %v", tc.line, tc.language, got, tc.want)
		}
	}
	waits := []lineCase{
		{"time.sleep(1)", "python", true}, {"sleep(1)", "python", false},
		{"setTimeout(f)", "typescript", true}, {"setTimeout (f)", "typescript", true}, {"setInterval(f)", "typescript", false},
		{"time.Sleep(d)", "go", true}, {"time.sleep(d)", "go", false},
		{"thread::sleep(d)", "rust", true}, {"sleep(d)", "rust", false},
		{"Thread.Sleep(1)", "csharp", true}, {"Task.Delay(1)", "csharp", true}, {"Thread.sleep(1)", "csharp", false},
		{"Thread.sleep(1)", "java", true}, {"Thread.Sleep(1)", "java", false},
		{"time.Sleep(d)", "ruby", false},
	}
	for _, tc := range waits {
		if got := hardWaitLine(tc.line, tc.language); got != tc.want {
			t.Errorf("hardWaitLine(%q, %q) = %v, want %v", tc.line, tc.language, got, tc.want)
		}
	}

	names := []struct {
		language, sourceDir, sourceStem, testPath string
		want                                      bool
	}{
		{"go", "svc", "svc", "svc/other_test.go", true}, {"go", "svc", "svc", "lib/svc_test.go", false}, {"go", "svc", "svc", "svc/helper.go", false},
		{"python", "pkg", "core", "tests/test_core.py", true}, {"python", "pkg", "core", "pkg/core_test.py", true}, {"python", "pkg", "core", "tests/test_other.py", false},
		{"typescript", "src", "app", "src/app.test.ts", true}, {"typescript", "src", "app", "x/App.Spec.js", true}, {"typescript", "src", "app", "src/apps.test.ts", false},
		{"java", "src/main/java/a", "svc", "x/SvcTest.java", true}, {"java", "src/main/java/a", "svc", "x/SvcTests.java", true}, {"java", "src/main/java/a", "svc", "src/test/java/a/Other.java", true}, {"java", "src/main/java/a", "svc", "src/test/java/b/Other.java", false},
		{"csharp", "cs", "svc", "cs/SvcTest.cs", true}, {"csharp", "cs", "svc", "cs/SvcTests.cs", true}, {"csharp", "cs", "svc", "cs/Other.cs", false},
		{"rust", "src", "lib", "tests/lib.rs", false}, {"ruby", "a", "a", "a/a_test.rb", false},
	}
	for _, tc := range names {
		if got := mappedByName(tc.language, tc.sourceDir, tc.sourceStem, tc.testPath); got != tc.want {
			t.Errorf("mappedByName(%q, %q, %q, %q) = %v, want %v", tc.language, tc.sourceDir, tc.sourceStem, tc.testPath, got, tc.want)
		}
	}

	languages := map[string]string{
		"a.py": "python", "a.ts": "typescript", "a.tsx": "typescript", "a.js": "typescript", "a.jsx": "typescript", "a.mjs": "typescript", "a.cjs": "typescript",
		"a.go": "go", "a.rs": "rust", "a.cs": "csharp", "a.java": "java", "a.kt": "java", "a.kts": "java", "A.PY": "python",
		"a.rb": "", "build.gradle.kts": "", "build.rs": "", "module-info.java": "", "package-info.java": "", "a.d.ts": "",
		"jest.config.js": "", "x.config.mjs": "", "webpack.dev.cjs": "", "babel.rc.jsx": "", "tailwind.x.tsx": "", "eslint.x.ts": "", "vitest.py": "python", "next.go": "go",
	}
	for name, want := range languages {
		if got := sourceLanguage(name); got != want {
			t.Errorf("sourceLanguage(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCharacterizeScoringHelpers(t *testing.T) {
	grades := map[int]string{100: "A", 90: "A", 89: "B", 80: "B", 79: "C", 70: "C", 69: "D", 60: "D", 59: "F", 0: "F"}
	for score, want := range grades {
		if got := grade(score); got != want {
			t.Errorf("grade(%d) = %s, want %s", score, got, want)
		}
	}
	severities := map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4, "": 4}
	for severity, want := range severities {
		if got := severityRank(severity); got != want {
			t.Errorf("severityRank(%q) = %d, want %d", severity, got, want)
		}
	}
	risks := map[string]int{"high": 0, "medium": 1, "low": 2, "": 2}
	for level, want := range risks {
		if got := riskRank(level); got != want {
			t.Errorf("riskRank(%q) = %d, want %d", level, got, want)
		}
	}
	finding := func(severity string) []model.QualityFinding {
		return []model.QualityFinding{{Severity: "low"}, {Severity: severity}}
	}
	riskCases := []struct {
		score    int
		severity string
		want     string
	}{
		{100, "critical", "critical"}, {100, "high", "high"}, {59, "low", "high"}, {60, "low", "moderate"}, {79, "medium", "moderate"}, {80, "info", "low"},
	}
	for _, tc := range riskCases {
		if got := risk(tc.score, finding(tc.severity)); got != tc.want {
			t.Errorf("risk(%d, %s) = %s, want %s", tc.score, tc.severity, got, tc.want)
		}
	}
	summary := summarize([]model.QualityFinding{{Severity: "critical"}, {Severity: "high"}, {Severity: "high"}, {Severity: "medium"}, {Severity: "low"}, {Severity: "info"}, {Severity: "other"}})
	if summary != (model.FindingSummary{Critical: 1, High: 2, Medium: 1, Low: 1, Info: 1}) {
		t.Errorf("summary = %+v", summary)
	}
	if got := weightedScore(nil); got != 0 {
		t.Errorf("weightedScore(nil) = %d", got)
	}
	if got := weightedScore([]model.QualityDimension{{Score: 150, Weight: 1}, {Score: -20, Weight: 1}, {Score: 51, Weight: 2}}); got != 51 {
		t.Errorf("weightedScore clamps to %d, want 51", got)
	}
	sha := map[string]bool{
		"0123456789abcdef0123456789abcdef01234567": true,
		"0123456789ABCDEF0123456789abcdef01234567": false,
		"0123456789abcdef0123456789abcdef0123456":  false,
		"0123456789abcdef0123456789abcdef0123456g": false,
		"": false,
	}
	for value, want := range sha {
		if got := isFullSHA1(value); got != want {
			t.Errorf("isFullSHA1(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestCharacterizeLexicalScanners(t *testing.T) {
	var quotes quoteState
	lines := []string{`a "b \" c" d 'e' f`, "g `raw \\", "still raw` h \"open", `closed" i`}
	var got []string
	for _, line := range lines {
		got = append(got, quotes.strip(line))
	}
	want := []string{"a    d    f", "g  ", "  h  ", "  i"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("strip line %d = %q, want %q", i, got[i], want[i])
		}
	}

	branchCases := []struct {
		language, source string
		want             int
	}{
		{"python", "# if\nif a:\nelif b:\nwhile c:\nexcept E:\nfor x in y:\ncase 1:\nswitch\n", 6},
		{"typescript", "// if\n/* if */\n * if\nif (a && b || c) {}\nwhile (x) {}\ncatch (e) {}\nswitch (a) { case 1: }\nselect\n", 7},
		{"go", "if a {\n}\nselect {\ncase <-c:\n}\nswitch {\n}\nfor {\n}\nwhile\ns := \"if for && ||\"\n", 5},
		{"rust", "match a {\n}\nwhile b {\n}\nif c {\n}\nswitch\n", 3},
		{"java", "catch (E e) {}\nswitch (a) {}\nwhile (a) {}\nmatch\n", 3},
		{"ruby", "if a\nfor b\ncase c\nwhile d\n", 3},
	}
	for _, tc := range branchCases {
		if got := countBranches([]byte(tc.source), tc.language); got != tc.want {
			t.Errorf("countBranches(%s) = %d, want %d", tc.language, got, tc.want)
		}
	}

	signalCases := []struct {
		language, source string
		asserts, funcs   int
	}{
		{"python", "# assert x\ndef test_a():\n    assert x\n    self.assertTrue(x)\n  def test_b():\n    pytest.raises(E)\n", 3, 2},
		{"typescript", "// expect(\nit('a', () => { expect(1).toBe(1); });\ntest ('b', () => {});\nx.toEqual(1)\nassert.ok(1)\n", 3, 2},
		{"go", "func TestA(t *testing.T) {\n\tt.Errorf(\"x\")\n\trequire.NoError(t, err)\n}\n// func TestB\n\tfunc TestIndented() {}\nvar s = \"func Test\"\n", 2, 2},
		{"rust", "#[test]\nfn a() { assert!(x); }\n#[should_panic]\n", 2, 1},
		{"csharp", "[Fact]\n[Test]\n[TestMethod]\nAssert.True(x);\nx.Should().Be(1);\n", 2, 3},
		{"java", "@Test\nvoid a() { assertThat(x); verify(m); }\n", 1, 1},
		{"ruby", "assert x\n", 0, 0},
	}
	for _, tc := range signalCases {
		asserts, funcs := countTestSignals([]byte(tc.source), tc.language)
		if asserts != tc.asserts || funcs != tc.funcs {
			t.Errorf("countTestSignals(%s) = %d asserts, %d funcs; want %d, %d", tc.language, asserts, funcs, tc.asserts, tc.funcs)
		}
	}
}
