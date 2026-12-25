package report

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhl-labs/test-cli/internal/model"
)

func TestFileNameAndUnknownFormat(t *testing.T) {
	want := map[string]string{
		FormatJSON:      "report.json",
		FormatJUnit:     "junit.xml",
		FormatCobertura: "coverage.cobertura.xml",
		FormatMarkdown:  "report.md",
		FormatHTML:      "index.html",
		"custom":        "custom",
	}
	for format, name := range want {
		if got := FileName(format); got != name {
			t.Errorf("FileName(%q) = %q, want %q", format, got, name)
		}
	}
	paths, err := Write(sampleReport(), "yaml", t.TempDir(), "")
	if err == nil || err.Error() != "unknown format: yaml" || paths != nil {
		t.Fatalf("Write(yaml) = %v, %v; want nil paths and the unknown-format error", paths, err)
	}
}

func TestGradeClassBands(t *testing.T) {
	cases := []struct {
		pct  float64
		want string
	}{{100, "high"}, {90, "high"}, {89.9, "good"}, {75, "good"}, {74.9, "medium"}, {50, "medium"}, {49.9, "low"}, {0, "low"}}
	for _, c := range cases {
		if got := gradeClass(c.pct); got != c.want {
			t.Errorf("gradeClass(%v) = %q, want %q", c.pct, got, c.want)
		}
	}
}

func TestDurationTextSwitchesUnitsAtOneSecond(t *testing.T) {
	cases := map[float64]string{0: "0 ms", 999.4: "999 ms", 1000: "1.00 s", 2345: "2.35 s"}
	for ms, want := range cases {
		if got := durationText(ms); got != want {
			t.Errorf("durationText(%v) = %q, want %q", ms, got, want)
		}
	}
}

func TestOutcomeAndLabels(t *testing.T) {
	cases := []struct {
		summary model.TestSummary
		want    string
	}{
		{model.TestSummary{}, "none"},
		{model.TestSummary{Total: 2, Skipped: 2}, "none"},
		{model.TestSummary{Total: 2, Passed: 2}, "pass"},
		{model.TestSummary{Total: 2, Passed: 1, Failed: 1}, "fail"},
		{model.TestSummary{Total: 2, Passed: 1, Errors: 1}, "fail"},
	}
	for _, c := range cases {
		if got := outcomeOf(c.summary).label("pass", "fail", "none"); got != c.want {
			t.Errorf("outcome of %+v = %q, want %q", c.summary, got, c.want)
		}
	}
}

func TestCommonCoveragePrefix(t *testing.T) {
	files := func(paths ...string) []model.FileCoverage {
		var out []model.FileCoverage
		for _, p := range paths {
			out = append(out, model.FileCoverage{Path: p})
		}
		return out
	}
	cases := []struct {
		name  string
		paths []string
		want  string
	}{
		{"no files", nil, ""},
		{"single file is never trimmed", []string{"src/app/a.go"}, ""},
		{"deep shared directories", []string{"src/app/core/a.go", "./src/app/web/b.ts"}, "src/app/"},
		{"single shared top-level directory is kept", []string{"src/a.go", "src/b.go"}, ""},
		{"nothing shared", []string{"a/x.go", "b/y.go"}, ""},
		{"file name is not a directory", []string{"src/app/a.go", "src/app"}, ""},
		{"prefix shrinks across files", []string{"a/b/c/x.go", "a/b/c/y.go", "a/b/z.go"}, "a/b/"},
	}
	for _, c := range cases {
		if got := commonCoveragePrefix(files(c.paths...)); got != c.want {
			t.Errorf("%s: prefix = %q, want %q", c.name, got, c.want)
		}
	}
	if got := trimCoveragePrefix("./src/app/core/a.go", "src/app/"); got != "core/a.go" {
		t.Errorf("trimCoveragePrefix = %q", got)
	}
	if got := trimCoveragePrefix(`./a.go`, ""); got != "a.go" {
		t.Errorf("trimCoveragePrefix without prefix = %q", got)
	}
}

func TestCoverageTreeOrdersRootDirectoriesThenFiles(t *testing.T) {
	rows := buildCoverageTree([]model.FileCoverage{
		{Path: "pkg/b.go", Lines: model.Metric{Covered: 1, Total: 4, Pct: 25}, Branches: model.Metric{Covered: 1, Total: 2, Pct: 50}},
		{Path: "a.go", Lines: model.Metric{Covered: 2, Total: 2, Pct: 100}},
		{Path: "pkg/sub/c.go", Lines: model.Metric{Covered: 0, Total: 2}},
	})
	var got []string
	for _, row := range rows {
		kind := "file"
		if row.IsDir {
			kind = "dir"
		}
		got = append(got, kind+":"+row.Path)
	}
	want := []string{"dir:.", "file:a.go", "dir:pkg", "file:pkg/b.go", "dir:pkg/sub", "file:pkg/sub/c.go"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("tree order = %v, want %v", got, want)
	}
	root := rows[0]
	if root.Files != 3 || root.Covered != 3 || root.Total != 8 || root.Pct != "37.5%" || root.Grade != "low" || root.Depth != 0 || root.Label != "." {
		t.Errorf("root row = %+v", root)
	}
	pkg := rows[2]
	if pkg.Files != 2 || pkg.Covered != 1 || pkg.Total != 6 || pkg.Depth != 1 || pkg.Indent != 18 || pkg.Label != "pkg" || pkg.Branches.Pct != 50 {
		t.Errorf("pkg row = %+v", pkg)
	}
	leaf := rows[5]
	if leaf.IsDir || leaf.Depth != 3 || leaf.Indent != 54 || leaf.Label != "c.go" || leaf.Slug != slugFor("pkg/sub/c.go") {
		t.Errorf("leaf row = %+v", leaf)
	}
}

func TestLineClassesWithAndWithoutSource(t *testing.T) {
	hits := map[int]int{1: 3, 2: 0, 3: -1}
	for ln, want := range map[int]int{1: 3, 2: 0, 3: -1, 4: -1} {
		if got := hitOrNeg(hits, ln); got != want {
			t.Errorf("hitOrNeg(line %d) = %d, want %d", ln, got, want)
		}
	}
	for ln, want := range map[int]string{1: "hit", 2: "miss", 3: "neutral", 4: "neutral"} {
		if got := classFor(hits, ln); got != want {
			t.Errorf("classFor(line %d) = %q, want %q", ln, got, want)
		}
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\r\nfunc A() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := model.FileCoverage{Path: "example.com/mod/a.go", LineHits: []model.LineHit{{Line: 2, Hits: 0}}}
	withSource := buildCoverageFile(f, root)
	if !withSource.HasSource || len(withSource.Lines) != 3 {
		t.Fatalf("with source: %+v", withSource)
	}
	if l := withSource.Lines[0]; l.Number != 1 || l.Hits != -1 || l.Class != "neutral" || l.Code != "package a" {
		t.Errorf("uninstrumented source line = %+v", l)
	}
	if l := withSource.Lines[1]; l.Hits != 0 || l.Class != "miss" || l.Code != "func A() {}" {
		t.Errorf("missed source line = %+v", l)
	}
	hitsOnly := buildCoverageFile(f, "")
	if hitsOnly.HasSource || len(hitsOnly.Lines) != 1 || hitsOnly.Lines[0].Class != "miss" || hitsOnly.Lines[0].Code != "" {
		t.Errorf("without source: %+v", hitsOnly)
	}
	if lines := readSource(root, "notes.txt"); lines != nil {
		t.Errorf("unsupported extension was read: %v", lines)
	}
}

func TestRenderTemplateRemovesPartialPageOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "page.html")
	err := renderTemplate("missing.html.tmpl", path, nil)
	if err == nil || !strings.Contains(err.Error(), "missing.html.tmpl") {
		t.Fatalf("renderTemplate error = %v, want the template error", err)
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("a clean cleanup must not add to the render error: %q", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("failed page was left behind: %v", statErr)
	}
}

func TestWritersReportUnwritableDestinations(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A regular file where a directory is needed makes every writer fail.
	under := filepath.Join(blocker, "out")
	if err := writeFile(filepath.Join(under, "report.md"), "x"); err == nil {
		t.Error("writeFile beneath a regular file succeeded")
	}
	if err := renderTemplate("dashboard.html.tmpl", filepath.Join(under, "index.html"), nil); err == nil {
		t.Error("renderTemplate beneath a regular file succeeded")
	}
	r := sampleReport()
	for _, format := range AllFormats {
		if paths, err := Write(r, format, under, ""); err == nil {
			t.Errorf("Write(%s) beneath a regular file succeeded: %v", format, paths)
		}
	}
	// A directory squatting on the page path fails at file creation.
	squatted := filepath.Join(dir, "site")
	if err := os.MkdirAll(filepath.Join(squatted, "index.html"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(r, FormatHTML, squatted, ""); err == nil {
		t.Error("Write(html) over a directory named index.html succeeded")
	}
}

func TestSmallTextHelpers(t *testing.T) {
	if got := firstNonEmptyText("", "", "x", "y"); got != "x" {
		t.Errorf("firstNonEmptyText = %q", got)
	}
	if got := firstNonEmptyText("", ""); got != "" {
		t.Errorf("firstNonEmptyText of blanks = %q", got)
	}
	if got := listedUncoveredLines([]int{3, 9}); got != "L3, L9" {
		t.Errorf("listedUncoveredLines = %q", got)
	}
	many := make([]int, 20)
	for i := range many {
		many[i] = i + 1
	}
	if got := listedUncoveredLines(many); got != "L1, L2, L3, L4, L5, L6, L7, L8, L9, L10, L11, L12" {
		t.Errorf("listedUncoveredLines capped = %q", got)
	}
	if got := worstFiles([]model.FileCoverage{
		{Path: "none.go"},
		{Path: "b.go", Lines: model.Metric{Total: 2, Pct: 80}},
		{Path: "a.go", Lines: model.Metric{Total: 2, Pct: 10}},
	}, 1); len(got) != 1 || got[0].Path != "a.go" {
		t.Errorf("worstFiles = %+v", got)
	}
}
