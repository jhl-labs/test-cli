package analysis

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jhl-labs/test-cli/internal/model"
)

func sampleRiskReport() *model.Report { return &model.Report{} }

func mkFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, content)
}

func relPaths(r *model.Report) map[string]string {
	out := map[string]string{}
	for _, f := range r.Coverage.Files {
		out[f.Path] = f.RelPath
	}
	return out
}

func coverageReport(paths ...string) *model.Report {
	r := &model.Report{}
	for _, p := range paths {
		r.Coverage.Files = append(r.Coverage.Files, model.FileCoverage{Path: p, Lines: model.Metric{Covered: 4, Total: 4}})
	}
	r.Normalize()
	return r
}

// Go coverage profiles name files by module import path. The module path of
// the fixture ends in "app" and the module also has an app/ directory, which
// is exactly where suffix guessing picks the wrong file or gives up.
func TestRelPathMapsGoModuleImportPaths(t *testing.T) {
	root := t.TempDir()
	mkFile(t, root, "go.mod", "module example.com/acme/app // service\n\ngo 1.24\n")
	mkFile(t, root, "main.go", goBody)
	mkFile(t, root, "app/main.go", goBody)
	mkFile(t, root, "internal/calc/calc.go", goBody)
	mkFile(t, root, "docs/gen.go", goBody) // not scanned (ignored dir) but still a module file

	r := coverageReport(
		"example.com/acme/app/main.go",
		"example.com/acme/app/app/main.go",
		"example.com/acme/app/internal/calc/calc.go",
		"example.com/acme/app/docs/gen.go",
		"example.com/acme/app/internal/calc/deleted.go",
		"example.com/other/dep/main.go",
	)
	Evaluate(r, root)
	got := relPaths(r)
	want := map[string]string{
		"example.com/acme/app/main.go":                  "main.go",
		"example.com/acme/app/app/main.go":              "app/main.go",
		"example.com/acme/app/internal/calc/calc.go":    "internal/calc/calc.go",
		"example.com/acme/app/docs/gen.go":              "docs/gen.go",
		"example.com/acme/app/internal/calc/deleted.go": "",
		"example.com/other/dep/main.go":                 "",
	}
	for path, rel := range want {
		if got[path] != rel {
			t.Errorf("relPath[%s] = %q, want %q", path, got[path], rel)
		}
	}
	for _, f := range r.Coverage.Files {
		if _, ok := want[f.Path]; !ok {
			t.Errorf("coverage path was rewritten: %q", f.Path)
		}
	}
}

func TestRelPathForRootBelowModuleAndNestedModule(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mkFile(t, repo, "go.mod", "module example.com/mono\n")
	mkFile(t, repo, "svc/handler.go", goBody)
	mkFile(t, repo, "svc/tool/go.mod", "module \"example.com/tool\"\n")
	mkFile(t, repo, "svc/tool/run.go", goBody)
	mkFile(t, repo, "other/handler.go", goBody)

	r := coverageReport(
		"example.com/mono/svc/handler.go",
		"example.com/tool/run.go",
		"example.com/mono/other/handler.go", // exists, but outside the analyzed root
	)
	Evaluate(r, filepath.Join(repo, "svc"))
	got := relPaths(r)
	if got["example.com/mono/svc/handler.go"] != "handler.go" {
		t.Errorf("root below module: %q", got["example.com/mono/svc/handler.go"])
	}
	if got["example.com/tool/run.go"] != "tool/run.go" {
		t.Errorf("nested module: %q", got["example.com/tool/run.go"])
	}
	if got["example.com/mono/other/handler.go"] != "" {
		t.Errorf("file outside root must not be mapped: %q", got["example.com/mono/other/handler.go"])
	}
}

func TestRelPathForNonGoCoverageSpellings(t *testing.T) {
	root := t.TempDir()
	mkFile(t, root, "src/pkg/mod.py", "def f():\n    return 1\n")
	mkFile(t, root, "src/main/java/com/acme/Bar.java", "class Bar {}\n")
	mkFile(t, root, "a/util.ts", "export const a = 1\n")
	mkFile(t, root, "b/util.ts", "export const b = 1\n")
	outside := filepath.Join(t.TempDir(), "secret.py")
	writeFile(t, outside, "x = 1\n")
	if err := os.Symlink(outside, filepath.Join(root, "link.py")); err != nil {
		t.Skip("symlinks unavailable")
	}

	r := coverageReport(
		"src/pkg/mod.py",    // already root-relative
		"com/acme/Bar.java", // JaCoCo package path: unique component suffix
		"util.ts",           // two candidates: not mapped
		"link.py",           // resolves outside the root: not mapped
	)
	Evaluate(r, root)
	got := relPaths(r)
	want := map[string]string{
		"src/pkg/mod.py":    "src/pkg/mod.py",
		"com/acme/Bar.java": "src/main/java/com/acme/Bar.java",
		"util.ts":           "",
		"link.py":           "",
	}
	for path, rel := range want {
		if got[path] != rel {
			t.Errorf("relPath[%s] = %q, want %q", path, got[path], rel)
		}
	}
}

// Re-rendering a saved report without --source-root cannot verify anything on
// disk, so it must keep the mapping the original run recorded.
func TestRelPathKeptWhenNoRootIsAvailable(t *testing.T) {
	r := coverageReport("example.com/m/a.go")
	r.Coverage.Files[0].RelPath = "a.go"
	r.Normalize() // the report command normalizes before evaluating
	Evaluate(r, "")
	if r.Coverage.Files[0].RelPath != "a.go" {
		t.Errorf("relPath = %q, want it preserved", r.Coverage.Files[0].RelPath)
	}
}

// Risk analysis uses the same mapping: a root-level file whose name repeats in
// a subdirectory used to match two coverage entries and was scored as 0%.
func TestRiskCoverageFollowsRelPath(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "init", "-q")
	mkFile(t, root, "go.mod", "module example.com/m\n")
	mkFile(t, root, "calc.go", goBody)
	mkFile(t, root, "sub/calc.go", goBody)
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "c1")

	r := &model.Report{Coverage: model.CoverageReport{Files: []model.FileCoverage{
		{Path: "example.com/m/calc.go", Lines: model.Metric{Covered: 3, Total: 4}},
		{Path: "example.com/m/sub/calc.go", Lines: model.Metric{Covered: 1, Total: 4}},
	}}}
	r.Normalize()
	Evaluate(r, root)
	if r.Risk == nil {
		t.Fatal("risk analysis missing")
	}
	got := map[string]float64{}
	for _, f := range r.Risk.Files {
		got[f.Path] = f.CoveragePct
	}
	if got["calc.go"] != 75 || got["sub/calc.go"] != 25 {
		t.Errorf("risk coverage = %v, want calc.go 75 and sub/calc.go 25", got)
	}
}

func TestGoModulePath(t *testing.T) {
	cases := map[string]string{
		"module example.com/a\n\ngo 1.24\n":       "example.com/a",
		"// header\nmodule\texample.com/b // x\n": "example.com/b",
		"module \"example.com/c\"\n":              "example.com/c",
		"go 1.24\n":                               "",
		"modulex example.com/d\n":                 "",
		"module (\n\texample.com/e\n)\n":          "",
	}
	for input, want := range cases {
		if got := goModulePath([]byte(input)); got != want {
			t.Errorf("goModulePath(%q) = %q, want %q", input, got, want)
		}
	}
}
