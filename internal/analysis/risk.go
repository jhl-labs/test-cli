package analysis

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// ChurnWindowDays bounds the git history window used for churn counting. The
// CLI overrides it from .test-cli.json (riskChurnDays) before Evaluate runs.
var ChurnWindowDays = 90

const maxRiskFiles = 25

// The risk score is a weighted geometric mean of churn percentile, complexity
// percentile, and uncovered fraction; the exponents sum to 1.
const riskChurnExponent = 0.3
const riskComplexityExponent = 0.3
const riskCoverageExponent = 0.4

// analyzeRisk combines within-project churn and complexity percentiles with
// the uncovered fraction into a 0..1 risk score per source file. It returns
// nil whenever git history is unavailable so ingest-only runs are unaffected.
func analyzeRisk(r *model.Report, root string, stats []sourceFileStat) *model.RiskAnalysis {
	if root == "" || len(stats) == 0 {
		return nil
	}
	churn, ok := gitChurn(root)
	if !ok {
		return nil
	}
	coverage := newCoverageLookup(r.Coverage.Files)
	files := make([]model.RiskFile, 0, len(stats))
	for _, s := range stats {
		if !coverageExpected(root, s.Path, s.Language) {
			continue
		}
		files = append(files, model.RiskFile{Path: s.Path, Language: s.Language, Churn: churn[s.Path], Complexity: s.Complexity, CoveragePct: coverage.linePct(s.Path)})
	}
	if len(files) == 0 {
		return nil
	}
	scoreRiskFiles(files)
	sort.SliceStable(files, func(i, j int) bool {
		if files[i].RiskScore != files[j].RiskScore {
			return files[i].RiskScore > files[j].RiskScore
		}
		return files[i].Path < files[j].Path
	})
	return &model.RiskAnalysis{Base: fmt.Sprintf("%d days", ChurnWindowDays), Files: capped(files, maxRiskFiles)}
}

// gitChurn counts, per root-relative path, the commits in the churn window
// that touched it. ok is false when git history is unavailable.
func gitChurn(root string) (map[string]int, bool) {
	// --relative reports paths relative to root (not the repository top level)
	// and drops commits' files outside it, so churn lines up with scanned
	// source paths when the target is a subdirectory of a monorepo.
	out, err := gitOutput(root, "-c", "core.quotePath=false", "log", fmt.Sprintf("--since=%d.days", ChurnWindowDays), "--name-only", "--relative", "--pretty=format:")
	if err != nil {
		return nil, false
	}
	churn := map[string]int{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			churn[filepath.ToSlash(line)]++
		}
	}
	return churn, true
}

// coverageLookup resolves a scanned source path to its coverage entry. A
// coverage file already mapped to a file under root (relPath) belongs to
// exactly that file; only unmapped entries take part in suffix matching.
type coverageLookup struct {
	mapped   map[string]model.FileCoverage
	unmapped map[string]model.FileCoverage
	paths    []string // distinct keys of unmapped, in report order
}

func newCoverageLookup(files []model.FileCoverage) coverageLookup {
	lookup := coverageLookup{mapped: map[string]model.FileCoverage{}, unmapped: map[string]model.FileCoverage{}, paths: make([]string, 0, len(files))}
	for _, f := range files {
		if f.RelPath != "" {
			if _, dup := lookup.mapped[f.RelPath]; !dup {
				lookup.mapped[f.RelPath] = f
			}
			continue
		}
		path := filepath.ToSlash(f.Path)
		if _, dup := lookup.unmapped[path]; !dup {
			lookup.paths = append(lookup.paths, path)
		}
		lookup.unmapped[path] = f
	}
	return lookup
}

// linePct is the line coverage reported for path, or 0 without evidence.
func (l coverageLookup) linePct(path string) float64 {
	fc, ok := l.mapped[path]
	if !ok {
		fc, ok = findCoverage(l.unmapped, l.paths, path)
	}
	if ok && fc.Lines.Total > 0 {
		return fc.Lines.Pct
	}
	return 0
}

// scoreRiskFiles fills RiskScore from each file's rank within the project.
func scoreRiskFiles(files []model.RiskFile) {
	churnPct := rankPercentiles(files, func(f model.RiskFile) float64 { return float64(f.Churn) })
	complexityPct := rankPercentiles(files, func(f model.RiskFile) float64 { return float64(f.Complexity) })
	for i := range files {
		gap := (100 - files[i].CoveragePct) / 100
		score := math.Pow(churnPct[i], riskChurnExponent) * math.Pow(complexityPct[i], riskComplexityExponent) * math.Pow(gap, riskCoverageExponent)
		files[i].RiskScore = math.Round(score*10000) / 10000
	}
}

// findCoverage matches a scanned source path against coverage report paths,
// tolerating coverage paths that carry extra leading directories. A suffix
// match is accepted only when it is unambiguous; guessing between two
// same-named files would attribute one file's coverage to the other.
func findCoverage(coverage map[string]model.FileCoverage, paths []string, path string) (model.FileCoverage, bool) {
	if fc, ok := coverage[path]; ok {
		return fc, true
	}
	if i, ok := uniqueSuffixMatch(paths, path); ok {
		return coverage[paths[i]], true
	}
	return model.FileCoverage{}, false
}

// rankPercentiles converts each value to its rank percentile in (0,1]. Ties
// share the percentile of their lowest rank, so the files with the least churn
// (including the common case of many never-changed files) get a small non-zero
// value instead of being promoted by the size of their tie group.
func rankPercentiles(files []model.RiskFile, value func(model.RiskFile) float64) []float64 {
	n := len(files)
	sorted := make([]float64, n)
	for i, f := range files {
		sorted[i] = value(f)
	}
	sort.Float64s(sorted)
	out := make([]float64, n)
	for i, f := range files {
		below := sort.SearchFloat64s(sorted, value(f)) // count of values < v
		out[i] = float64(below+1) / float64(n)
	}
	return out
}

func riskFindings(r *model.Report) []model.QualityFinding {
	if r.Risk == nil || len(r.Risk.Files) == 0 {
		return nil
	}
	top := r.Risk.Files[0]
	if top.RiskScore < riskHotspotScore {
		return nil
	}
	count := 0
	for _, f := range r.Risk.Files {
		if f.RiskScore >= riskHotspotScore {
			count++
		}
	}
	return []model.QualityFinding{{
		ID:             "RISK-001",
		Severity:       "high",
		Category:       categoryRisk,
		Title:          "High-churn, low-coverage risk hotspots",
		Detail:         "Files that change often, are comparatively complex, and lack coverage concentrate regression risk.",
		Evidence:       fmt.Sprintf("%d file(s) with risk score >= 0.6; top: %s (churn %d, complexity %d, coverage %.1f%%)", count, top.Path, top.Churn, top.Complexity, top.CoveragePct),
		Recommendation: "Add tests to the top entries of report.risk before lower-risk files; churn keeps re-exposing these paths.",
	}}
}
