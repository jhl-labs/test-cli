package analysis

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jhl-labs/test-cli/internal/model"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const goBody = "package p\n\nfunc F(a int) int {\n\tif a > 0 {\n\t\treturn a\n\t}\n\treturn 0\n}\n"

func TestAnalyzeRiskRanksChurnAndCoverage(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	gitRun(t, root, "init", "-q")
	writeFile(t, filepath.Join(root, "hot.go"), goBody)
	writeFile(t, filepath.Join(root, "cold.go"), goBody)
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "c1")
	for i := 0; i < 3; i++ {
		writeFile(t, filepath.Join(root, "hot.go"), goBody+"\n// rev\n")
		gitRun(t, root, "commit", "-aqm", "churn")
		writeFile(t, filepath.Join(root, "hot.go"), goBody)
		gitRun(t, root, "commit", "-aqm", "churn back")
	}
	r := &model.Report{Coverage: model.CoverageReport{Files: []model.FileCoverage{
		{Path: "cold.go", Lines: model.Metric{Covered: 8, Total: 8, Pct: 100}},
	}}}
	_, stats, ok := scanProject(root)
	if !ok {
		t.Fatal("scanProject failed")
	}
	risk := analyzeRisk(r, root, stats)
	if risk == nil || len(risk.Files) != 2 {
		t.Fatalf("risk = %+v", risk)
	}
	if risk.Files[0].Path != "hot.go" {
		t.Errorf("expected hot.go first, got %+v", risk.Files)
	}
	if risk.Files[0].RiskScore <= risk.Files[1].RiskScore {
		t.Errorf("scores not ordered: %+v", risk.Files)
	}
	for _, f := range risk.Files {
		if f.Path == "cold.go" && f.RiskScore > 0.05 {
			t.Errorf("fully covered file should score near zero: %+v", f)
		}
	}
}

func TestAnalyzeRiskNilWithoutGit(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.go"), goBody)
	_, stats, _ := scanProject(root)
	if risk := analyzeRisk(&model.Report{}, root, stats); risk != nil {
		t.Errorf("expected nil risk outside git repo, got %+v", risk)
	}
}

func TestRankPercentilesDoesNotPromoteTiedLowValues(t *testing.T) {
	files := []model.RiskFile{{Churn: 0}, {Churn: 0}, {Churn: 0}, {Churn: 4}}
	got := rankPercentiles(files, func(f model.RiskFile) float64 { return float64(f.Churn) })
	want := []float64{0.25, 0.25, 0.25, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("percentiles = %v, want %v", got, want)
		}
	}
}

// A repository with no recent churn must not report "high-churn" hotspots just
// because every file ties for the same (zero) churn.
func TestAnalyzeRiskWithoutChurnRaisesNoHotspotFinding(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	gitRun(t, root, "init", "-q")
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go"} {
		writeFile(t, filepath.Join(root, name), goBody)
	}
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "c1") // one shared commit: churn ties everywhere
	_, stats, _ := scanProject(root)
	r := &model.Report{}
	r.Risk = analyzeRisk(r, root, stats)
	if r.Risk == nil || len(r.Risk.Files) != 4 {
		t.Fatalf("risk = %+v", r.Risk)
	}
	if findings := riskFindings(r); len(findings) != 0 {
		t.Errorf("unexpected findings for zero-churn repo: %+v (files %+v)", findings, r.Risk.Files)
	}
}

func TestAnalyzeRiskCountsChurnForSubdirectoryTarget(t *testing.T) {
	repo := t.TempDir()
	repo, _ = filepath.EvalSymlinks(repo)
	gitRun(t, repo, "init", "-q")
	svc := filepath.Join(repo, "services", "api")
	if err := os.MkdirAll(svc, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(svc, "hot.go"), goBody)
	writeFile(t, filepath.Join(repo, "outside.go"), goBody)
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-qm", "c1")
	writeFile(t, filepath.Join(svc, "hot.go"), goBody+"\n// rev\n")
	gitRun(t, repo, "commit", "-aqm", "c2")

	_, stats, _ := scanProject(svc)
	risk := analyzeRisk(&model.Report{}, svc, stats)
	if risk == nil || len(risk.Files) != 1 || risk.Files[0].Path != "hot.go" || risk.Files[0].Churn != 2 {
		t.Fatalf("risk = %+v, want hot.go with churn 2", risk)
	}
}

func TestFindCoverageRejectsAmbiguousSuffixMatches(t *testing.T) {
	coverage := map[string]model.FileCoverage{
		"github.com/o/r/a/util.go": {Path: "github.com/o/r/a/util.go"},
		"github.com/o/r/b/util.go": {Path: "github.com/o/r/b/util.go"},
	}
	paths := []string{"github.com/o/r/a/util.go", "github.com/o/r/b/util.go"}
	if fc, ok := findCoverage(coverage, paths, "a/util.go"); !ok || fc.Path != "github.com/o/r/a/util.go" {
		t.Errorf("unique suffix not matched: %+v %v", fc, ok)
	}
	if _, ok := findCoverage(coverage, paths, "util.go"); ok {
		t.Error("ambiguous suffix must not match an arbitrary file")
	}
}

func TestCoverageNotExpectedForGoFilesExcludedFromBuild(t *testing.T) {
	root := t.TempDir()
	body := "package p\n\nfunc F() int { return 1 }\n"
	writeFile(t, filepath.Join(root, "always.go"), body)
	writeFile(t, filepath.Join(root, "never.go"), "//go:build testcli_never_set\n\n"+body)
	writeFile(t, filepath.Join(root, "x_plan9.go"), body)
	for name, want := range map[string]bool{"always.go": true, "never.go": false, "x_plan9.go": false} {
		if got := coverageExpected(root, name, "go"); got != want {
			t.Errorf("coverageExpected(%s) = %v, want %v", name, got, want)
		}
	}
}
