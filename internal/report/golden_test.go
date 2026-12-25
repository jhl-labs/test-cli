package report

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jhl-labs/test-cli/internal/model"
)

// updateGolden rewrites testdata/golden from the current renderers:
//
//	go test ./internal/report/ -run TestGolden -update-golden
var updateGolden = flag.Bool("update-golden", false, "rewrite internal/report/testdata/golden")

var goldenTime = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// richReport exercises every optional section of every renderer: two
// languages, more failures than the stdout cap, branch coverage, baseline
// comparison, history, changed-code coverage, risk, hotspots and smells.
func richReport() *model.Report {
	cases := []model.TestCase{
		{Name: "TestOK", Classname: "core", Status: model.StatusPassed, DurationMs: 12.5},
		{Name: "TestSkip", Status: model.StatusSkipped, Message: "needs network"},
		{Name: "TestErr", Status: model.StatusError, Message: "", Detail: "panic: nil map"},
		{Name: "Test|Pipe*", Status: model.StatusFailed, Message: "want `a` got <b>\nsecond line " + strings.Repeat("é", 320), Detail: "trace & more"},
	}
	for i := 0; i < 26; i++ {
		cases = append(cases, model.TestCase{Name: fmt.Sprintf("TestBulk%02d", i), Status: model.StatusFailed, Message: fmt.Sprintf("bulk failure %d", i), DurationMs: float64(i)})
	}
	r := &model.Report{
		ToolVersion: "v9.9.9-golden",
		GeneratedAt: goldenTime,
		Root:        "/repo",
		Source:      &model.Source{Commit: "0123456789abcdef0123456789abcdef01234567", Dirty: true},
		Languages:   []string{"go", "python"},
		Test: model.TestReport{Suites: []model.TestSuite{
			{Name: "core", Language: "go", File: "src/app/core/a_test.go", DurationMs: 1500, Cases: cases},
			{Name: "tests.test_b", Language: "python", Cases: []model.TestCase{
				{Name: "test_one", Status: model.StatusPassed, DurationMs: 2200},
				{Name: "test_two", Status: model.StatusPassed, DurationMs: 3},
			}},
			{Name: "anon", Cases: []model.TestCase{{Name: "t", Status: model.StatusPassed}}},
		}},
		Coverage: model.CoverageReport{Files: []model.FileCoverage{
			{Path: "src/app/core/a.go", Language: "go", Lines: model.Metric{Covered: 2, Total: 4}, Branches: model.Metric{Covered: 1, Total: 4},
				LineHits: []model.LineHit{{Line: 1, Hits: -1}, {Line: 3, Hits: 5}, {Line: 4, Hits: 0}, {Line: 5, Hits: 1}, {Line: 6, Hits: 0}}},
			{Path: "./src/app/core/util/b.py", Language: "python", Lines: model.Metric{Covered: 19, Total: 20},
				LineHits: []model.LineHit{{Line: 1, Hits: 1}, {Line: 2, Hits: 0}}},
			{Path: "src/app/web/c.ts", Language: "typescript", Lines: model.Metric{Covered: 8, Total: 10}, Branches: model.Metric{Covered: 3, Total: 3},
				LineHits: []model.LineHit{{Line: 2, Hits: 2}}},
			{Path: "src/app/web/empty.ts", Language: "typescript"},
			{Path: "src/app/d.go", Lines: model.Metric{Covered: 3, Total: 5}},
		}},
		Messages: []string{"first note", "second note"},
	}
	r.Normalize()
	r.Quality = model.QualityReport{
		Score: 62, Grade: "D", Risk: "high",
		Dimensions: []model.QualityDimension{
			{ID: "reliability", Name: "Reliability", Score: 40, Weight: 35, Detail: "28 of 31 failed | piped"},
			{ID: "coverage", Name: "Coverage", Score: 78, Weight: 30, Detail: "lines 82.1%"},
		},
		Summary: model.FindingSummary{Critical: 1, High: 2, Medium: 3, Low: 1},
		Static: model.StaticAnalysis{SourceFiles: 4, TestFiles: 2, SourceLines: 400, TestLines: 150, TestToSourceRatio: 0.375,
			Inventory: []model.LanguageInventory{{Language: "go", SourceFiles: 2, TestFiles: 1, SourceLines: 200, TestLines: 100}},
			Smells: []model.StaticSmell{
				{Rule: "disabled-test", Severity: "medium", Path: "src/app/core/a_test.go", Line: 12, Message: "t.Skip() | unconditional"},
				{Rule: "hard-wait", Severity: "low", Path: "tests/test_b.py", Line: 7, Message: "time.sleep(5)"},
			},
			TestMappings: []model.TestMapping{{SourcePath: "src/app/core/a.go", Language: "go", TestPaths: []string{"src/app/core/a_test.go"}, AssertionCount: 4, TestFuncCount: 2}},
		},
		SlowTests: []model.TestHotspot{
			{Language: "python", Suite: "tests.test_b", Name: "test_one", Status: "passed", DurationMs: 2200},
			{Language: "go", Suite: "core", Name: "TestOK", Status: "passed", DurationMs: 12.5},
			{Language: "go", Suite: "core", Name: "TestZero", Status: "passed", DurationMs: 0},
		},
		CoverageHotspots: []model.CoverageHotspot{
			{Path: "src/app/core/a.go", Language: "go", CoveragePct: 50, UncoveredLines: 2, Risk: "high"},
			{Path: "src/app/d.go", CoveragePct: 60, UncoveredLines: 40, Risk: "medium"},
			{Path: "src/app/web/c.ts", Language: "typescript", CoveragePct: 80, UncoveredLines: 0, Risk: "low"},
		},
		Comparison: &model.QualityComparison{
			BaselineGeneratedAt: goldenTime.Add(-48 * time.Hour),
			Regressed:           true,
			Score:               model.IntDelta{Before: 80, After: 62, Delta: -18},
			Tests:               model.IntDelta{Before: 30, After: 33, Delta: 3},
			Failures:            model.IntDelta{Before: 0, After: 28, Delta: 28},
			DurationMs:          model.FloatDelta{Before: 1000, After: 3700, Delta: 2700},
			LineCoveragePct:     model.FloatDelta{Before: 90, After: 82.1, Delta: -7.9},
			BranchCoveragePct:   model.FloatDelta{Before: 60, After: 57.1, Delta: -2.9},
			NewFailures: []model.TestChange{
				{Language: "go", Suite: "core", Name: "TestErr", PreviousStatus: "passed", CurrentStatus: "error"},
				{Language: "go", Suite: "core", Name: "Test_New", CurrentStatus: "failed"},
			},
			ResolvedFailures:     []model.TestChange{{Language: "python", Suite: "tests.test_b", Name: "test_two", PreviousStatus: "failed", CurrentStatus: "passed"}},
			CoverageRegressions:  []model.CoverageChange{{Path: "src/app/core/a.go", Language: "go", BeforePct: 100, AfterPct: 50, DeltaPct: -50}},
			CoverageImprovements: []model.CoverageChange{{Path: "src/app/web/c.ts", BeforePct: 70, AfterPct: 80, DeltaPct: 10}},
		},
		History: &model.QualityHistory{
			Runs: 3, WindowStart: goldenTime.Add(-72 * time.Hour), WindowEnd: goldenTime,
			QualityScore:    model.TrendMetric{First: 80, Last: 62, Delta: -18, Slope: -9, Direction: "declining"},
			LineCoveragePct: model.TrendMetric{First: 90, Last: 82.1, Delta: -7.9, Slope: -3.95, Direction: "declining"},
			TestDurationMs:  model.TrendMetric{First: 1000, Last: 3700, Delta: 2700, Slope: 1350, Direction: "slower"},
			Tests:           model.TrendMetric{First: 30, Last: 33, Delta: 3, Slope: 1.5, Direction: "growing"},
			Failures:        model.TrendMetric{First: 0, Last: 28, Delta: 28, Slope: 14, Direction: "rising"},
			Samples: []model.HistorySample{
				{GeneratedAt: goldenTime.Add(-72 * time.Hour), QualityScore: 80, LineCoveragePct: 90, Tests: 30, Failures: 0, DurationMs: 1000},
				{GeneratedAt: goldenTime, QualityScore: 62, LineCoveragePct: 82.1, Tests: 33, Failures: 28, DurationMs: 3700},
			},
			FlakyTests: []model.FlakyTest{{Language: "go", Suite: "core", Name: "TestErr`x", Observations: 3, Passed: 2, Failed: 1, FlakeRatePct: 33.3333, RecentStatuses: []string{"passed", "error", "passed"}}},
		},
		Changes: &model.ChangeAnalysis{
			Base: "origin/main", FilesChanged: 4, SourceFilesChanged: 3, ChangedLines: 60, CoverableLines: 40, CoveredLines: 25, UncoveredLines: 15, UnmappedLines: 2, FilesWithoutCoverage: 1, CoveragePct: 62.5,
			Files: []model.ChangedFileCoverage{
				{Path: "src/app/core/a.go", Language: "go", CoveragePath: "src/app/core/a.go", ChangedLines: 40, CoverableLines: 30, CoveredLines: 15, UncoveredLines: 15, CoveragePct: 50, CoverageReported: true, CoverageRequired: true,
					UncoveredLineNumbers: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}},
				{Path: "src/app/web/c.ts", Language: "typescript", ChangedLines: 10, CoverableLines: 10, CoveredLines: 8, UncoveredLines: 4, UnmappedLines: 2, CoveragePct: 80, CoverageReported: true,
					UncoveredLineNumbers: []int{4, 9}},
				{Path: "src/app/new.go", Language: "go", ChangedLines: 100, CoverageRequired: true},
			},
		},
	}
	for i := 0; i < 7; i++ {
		r.Quality.Findings = append(r.Quality.Findings, model.QualityFinding{
			ID: fmt.Sprintf("QA-%03d", i), Severity: []string{"critical", "high", "medium"}[i%3], Category: "reliability",
			Title: fmt.Sprintf("Finding %d | title", i), Detail: "detail", Evidence: strings.Repeat("evidence ", 15+i), Recommendation: "fix `it`",
		})
	}
	r.Risk = &model.RiskAnalysis{Base: "90d", Files: []model.RiskFile{
		{Path: "src/app/core/a.go", Language: "go", Churn: 12, Complexity: 30, CoveragePct: 50, RiskScore: 180.004},
		{Path: "src/app/d.go", Churn: 1, Complexity: 2, CoveragePct: 95, RiskScore: 0.1},
	}}
	return r
}

// passingReport is a green, single-language run with no optional sections
// beyond a non-regressed comparison and a change analysis without executable
// lines.
func passingReport() *model.Report {
	r := &model.Report{
		ToolVersion: "v9.9.9-golden",
		GeneratedAt: goldenTime,
		Root:        "/repo",
		Source:      &model.Source{Commit: "abc1234"},
		Languages:   []string{"go"},
		Test: model.TestReport{Suites: []model.TestSuite{{Name: "pkg", Language: "go", Cases: []model.TestCase{
			{Name: "TestA", Status: model.StatusPassed, DurationMs: 5},
		}}}},
		Coverage: model.CoverageReport{Files: []model.FileCoverage{
			{Path: "a.go", Language: "go", Lines: model.Metric{Covered: 2, Total: 2}, LineHits: []model.LineHit{{Line: 1, Hits: 1}, {Line: 2, Hits: 1}}},
			{Path: "pkg/b.go", Language: "go", Lines: model.Metric{Covered: 1, Total: 1}, LineHits: []model.LineHit{{Line: 1, Hits: 1}}},
		}},
	}
	r.Normalize()
	r.Quality = model.QualityReport{
		Score: 97, Grade: "A", Risk: "low",
		Dimensions: []model.QualityDimension{{ID: "reliability", Name: "Reliability", Score: 100, Weight: 35, Detail: "all passed"}},
		Comparison: &model.QualityComparison{BaselineGeneratedAt: goldenTime.Add(-time.Hour)},
		Changes:    &model.ChangeAnalysis{Base: "HEAD~1", FilesChanged: 1},
		History:    &model.QualityHistory{Runs: 1},
	}
	r.Risk = &model.RiskAnalysis{Base: "30d"}
	return r
}

// emptyReport has no tests and no coverage at all.
func emptyReport() *model.Report {
	r := &model.Report{ToolVersion: "v9.9.9-golden", GeneratedAt: goldenTime, Root: "/repo"}
	r.Normalize()
	r.Quality = model.QualityReport{Score: 0, Grade: "F", Risk: "critical"}
	return r
}

// goldenSourceRoot materialises readable sources for part of the coverage
// files so the heatmap pages render both the with-source and hits-only paths.
func goldenSourceRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"src/app/core/a.go": "package core\n\nfunc A() int {\n\tif x := 1; x > 0 {\r\n\t\treturn x\n\t}\n\treturn 0 // <tag> & \"quote\"\n}\n",
		"a.go":              "package a\nfunc A() {}\n",
	}
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// renderAllFormats renders every format of r into a fresh directory and
// returns relative path -> content, plus the stdout summary as "stdout.txt".
func renderAllFormats(t *testing.T, r *model.Report) map[string]string {
	t.Helper()
	root := goldenSourceRoot(t)
	out := t.TempDir()
	for _, format := range AllFormats {
		if _, err := Write(r, format, out, root); err != nil {
			t.Fatalf("write %s: %v", format, err)
		}
	}
	got := map[string]string{}
	err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(out, p)
		if err != nil {
			return err
		}
		got[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	WriteStdout(r, &stdout)
	got["stdout.txt"] = stdout.String()
	return got
}

func readGoldenDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	want := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		want[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("read golden %s (run with -update-golden to create): %v", dir, err)
	}
	return want
}

func firstDifference(a, b string) string {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	lo := max(0, i-80)
	return fmt.Sprintf("first difference at byte %d:\n got: %q\nwant: %q", i, a[lo:min(len(a), i+80)], b[lo:min(len(b), i+80)])
}

// TestGoldenOutputs pins every rendered byte of every format. The renderers
// are a public contract (CI artifacts, agents parsing report.md/stdout), so a
// refactor must not move a single character.
func TestGoldenOutputs(t *testing.T) {
	fixtures := map[string]func() *model.Report{
		"rich":    richReport,
		"passing": passingReport,
		"empty":   emptyReport,
	}
	for name, build := range fixtures {
		t.Run(name, func(t *testing.T) {
			got := renderAllFormats(t, build())
			dir := filepath.Join("testdata", "golden", name)
			if *updateGolden {
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				for rel, content := range got {
					if err := writeFile(filepath.Join(dir, filepath.FromSlash(rel)), content); err != nil {
						t.Fatal(err)
					}
				}
				return
			}
			want := readGoldenDir(t, dir)
			names := make([]string, 0, len(got))
			for rel := range got {
				names = append(names, rel)
			}
			sort.Strings(names)
			for _, rel := range names {
				expected, ok := want[rel]
				if !ok {
					t.Errorf("%s: rendered but has no golden file", rel)
					continue
				}
				if got[rel] != expected {
					t.Errorf("%s differs from golden; %s", rel, firstDifference(got[rel], expected))
				}
			}
			for rel := range want {
				if _, ok := got[rel]; !ok {
					t.Errorf("%s: golden file was not rendered", rel)
				}
			}
		})
	}
}
