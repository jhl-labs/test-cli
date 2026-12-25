package model

import (
	"encoding/json"
	"flag"
	"math"
	"os"
	"path/filepath"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/*.golden.json from current output")

func assertGolden(t *testing.T, name string, got any) {
	t.Helper()
	data, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	path := filepath.Join("testdata", name+".golden.json")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden (run with -update): %v", err)
	}
	if string(want) != string(data) {
		t.Fatalf("%s output changed.\n--- want\n%s\n--- got\n%s", name, want, data)
	}
}

// TestCharacterizeNormalize pins every rollup, repair and ordering rule of
// Normalize on one report that exercises all of its branches.
func TestCharacterizeNormalize(t *testing.T) {
	r := &Report{
		Languages: []string{" go ", "", "python", "go", "  ", "csharp", "python"},
		Test: TestReport{Suites: []TestSuite{
			{Name: "zeta", Language: "python", DurationMs: 40, Cases: []TestCase{
				{Name: "p", Status: StatusPassed, DurationMs: 1.5},
				{Name: "f", Status: StatusFailed, DurationMs: 2},
				{Name: "s", Status: StatusSkipped, DurationMs: -3},
				{Name: "e", Status: StatusError, DurationMs: math.NaN()},
				{Name: "inf", Status: StatusPassed, DurationMs: math.Inf(1)},
				{Name: "missing"},
				{Name: "bogus", Status: "flaky"},
				{Name: "bogus-with-message", Status: "weird", Message: "kept"},
				{Name: "missing-with-message", Message: "kept too"},
			}},
			{Name: "beta", Language: "python", DurationMs: -1, Cases: []TestCase{{Name: "a", Status: StatusPassed, DurationMs: 7}}},
			{Name: "alpha", Language: "python", DurationMs: math.NaN(), Cases: []TestCase{{Name: "a", Status: StatusPassed, DurationMs: 3}}},
			{Name: "inf", Language: "go", DurationMs: math.Inf(-1), Cases: []TestCase{{Name: "a", Status: StatusSkipped, DurationMs: 4}}},
			{Name: "empty", Language: "go"},
			{Name: "alpha", Language: "python", Cases: []TestCase{{Name: "second-alpha-stays-after-first", Status: StatusPassed}}},
		}},
		Coverage: CoverageReport{Files: []FileCoverage{
			{Path: "./z\\file.go", Lines: Metric{Covered: 1, Total: 2}, Branches: Metric{Covered: 1, Total: 4},
				LineHits: []LineHit{{Line: 3, Hits: 0}, {Line: 1, Hits: 2}, {Line: 0, Hits: 5}, {Line: -2, Hits: 5}, {Line: 9, Hits: -7}, {Line: 8, Hits: -1}}},
			{Path: "z/file.go", Language: "go", RelPath: "rel/z/file.go", Lines: Metric{Covered: 9, Total: 9}, Branches: Metric{Covered: 3, Total: 4},
				LineHits: []LineHit{{Line: 3, Hits: 4}, {Line: 1, Hits: 1}, {Line: 8, Hits: 0}, {Line: 5, Hits: 0}}},
			{Path: " z/file.go ", Language: "ignored", RelPath: "ignored", Branches: Metric{Covered: 2, Total: 4}},
			{Path: "summary/only.py", Language: "python", Lines: Metric{Covered: 3, Total: 10}},
			{Path: "summary/only.py", Lines: Metric{Covered: 5, Total: 10}, Branches: Metric{Covered: 1, Total: 2}},
			{Path: "summary/only.py", Lines: Metric{Covered: 9, Total: 8}},
			{Path: "broken/metrics.py", Lines: Metric{Covered: 7, Total: 5}, Branches: Metric{Covered: -2, Total: 3}},
			{Path: "broken/negative.py", Lines: Metric{Covered: 1, Total: -5}},
			{Path: "a/uninstrumented.py", Lines: Metric{Covered: 4, Total: 4}, LineHits: []LineHit{{Line: 1, Hits: -1}}},
		}},
	}
	r.Normalize()
	if r.Schema != SchemaID {
		t.Fatalf("schema = %q", r.Schema)
	}
	assertGolden(t, "normalize", r)

	// Normalize is idempotent: a second pass must not move any number.
	before, _ := json.Marshal(r)
	r.Normalize()
	after, _ := json.Marshal(r)
	if string(before) != string(after) {
		t.Fatalf("second Normalize changed the report:\n%s\n%s", before, after)
	}
}

func TestCharacterizeNormalizeKeepsExplicitSchemaAndEmptyReport(t *testing.T) {
	r := &Report{Schema: "custom@9"}
	r.Normalize()
	if r.Schema != "custom@9" {
		t.Fatalf("explicit schema overwritten: %q", r.Schema)
	}
	if r.Test.Summary != (TestSummary{}) || r.Coverage.Summary != (CoverageSummary{}) {
		t.Fatalf("empty report produced non-zero summaries: %+v %+v", r.Test.Summary, r.Coverage.Summary)
	}
	if r.Coverage.Files == nil || len(r.Coverage.Files) != 0 {
		t.Fatalf("coverage files = %#v, want empty non-nil slice", r.Coverage.Files)
	}
	if r.Languages != nil {
		t.Fatalf("languages = %#v, want nil", r.Languages)
	}
}

func TestCharacterizeMetricAndPassRateEdges(t *testing.T) {
	for _, tc := range []struct{ in, want Metric }{
		{Metric{Covered: 1, Total: -2, Pct: 50}, Metric{}},
		{Metric{Covered: -1, Total: 4, Pct: 50}, Metric{Total: 4}},
		{Metric{Covered: 9, Total: 4}, Metric{Covered: 4, Total: 4, Pct: 100}},
		{Metric{Covered: 1, Total: 4}, Metric{Covered: 1, Total: 4, Pct: 25}},
	} {
		got := tc.in
		got.Recompute()
		if got != tc.want {
			t.Errorf("Recompute(%+v) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
	if got := (TestSummary{Total: 2, Skipped: 2}).PassRate(); got != 1 {
		t.Errorf("all-skipped pass rate = %v, want 1", got)
	}
	if got := (TestSummary{}).PassRate(); got != 1 {
		t.Errorf("empty pass rate = %v, want 1", got)
	}
	if !betterMetric(Metric{Total: 2}, Metric{Total: 1, Covered: 1}) || !betterMetric(Metric{Total: 2, Covered: 2}, Metric{Total: 2, Covered: 1}) ||
		betterMetric(Metric{Total: 2, Covered: 1}, Metric{Total: 2, Covered: 1}) || betterMetric(Metric{Total: 1, Covered: 1}, Metric{Total: 2}) {
		t.Error("betterMetric must prefer larger totals, then larger covered counts, and reject ties")
	}
}
