package analysis

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Compare attaches a baseline comparison and regression findings to current.
// Both reports should already be normalized and evaluated. Two reports are
// sufficient for regression detection, but deliberately not for flakiness.
func Compare(current, baseline *model.Report) {
	c := &model.QualityComparison{
		BaselineGeneratedAt: baseline.GeneratedAt,
		Score:               intDelta(baseline.Quality.Score, current.Quality.Score),
		Tests:               intDelta(baseline.Test.Summary.Total, current.Test.Summary.Total),
		Failures:            intDelta(failureCount(baseline), failureCount(current)),
		DurationMs:          floatDelta(baseline.Test.Summary.DurationMs, current.Test.Summary.DurationMs),
		LineCoveragePct:     floatDelta(baseline.Coverage.Summary.Lines.Pct, current.Coverage.Summary.Lines.Pct),
		BranchCoveragePct:   floatDelta(baseline.Coverage.Summary.Branches.Pct, current.Coverage.Summary.Branches.Pct),
	}
	c.NewFailures, c.ResolvedFailures = compareFailures(current, baseline)
	c.CoverageRegressions, c.CoverageImprovements = compareCoverage(current, baseline)
	c.Regressed = comparisonRegressed(c, current, baseline)
	current.Quality.Comparison = c

	// Replace previous comparison findings when Compare is invoked repeatedly.
	replaceDerivedFindings(&current.Quality, comparisonFindings(c, current, baseline), prefixRegression)
}

func compareFailures(current, baseline *model.Report) (newFailures, resolved []model.TestChange) {
	before := testStatuses(baseline)
	after := testStatuses(current)
	for key, state := range after {
		if !isFailure(state.status) {
			continue
		}
		previous, existed := before[key]
		if !existed || !isFailure(previous.status) {
			newFailures = append(newFailures, model.TestChange{Language: state.language, Suite: state.suite, Classname: state.classname, Name: state.name, PreviousStatus: previous.status, CurrentStatus: state.status})
		}
	}
	for key, state := range before {
		if !isFailure(state.status) {
			continue
		}
		currentState, stillExists := after[key]
		if stillExists && !isFailure(currentState.status) {
			resolved = append(resolved, model.TestChange{Language: state.language, Suite: state.suite, Classname: state.classname, Name: state.name, PreviousStatus: state.status, CurrentStatus: currentState.status})
		}
	}
	sortTestChanges(newFailures)
	sortTestChanges(resolved)
	return newFailures, resolved
}

type testState struct {
	language, suite, classname, name, status string
}

func testStatuses(r *model.Report) map[string]testState {
	out := map[string]testState{}
	for _, suite := range r.Test.Suites {
		for _, test := range suite.Cases {
			key := strings.Join([]string{suite.Language, suite.Name, test.Classname, test.Name}, "\x00")
			out[key] = testState{language: suite.Language, suite: suite.Name, classname: test.Classname, name: test.Name, status: test.Status}
		}
	}
	return out
}

func sortTestChanges(changes []model.TestChange) {
	key := func(c model.TestChange) string {
		return strings.Join([]string{c.Language, c.Suite, c.Classname, c.Name}, "\x00")
	}
	sort.SliceStable(changes, func(i, j int) bool { return key(changes[i]) < key(changes[j]) })
}

func compareCoverage(current, baseline *model.Report) (regressions, improvements []model.CoverageChange) {
	before := map[string]model.FileCoverage{}
	for _, file := range baseline.Coverage.Files {
		before[comparisonPath(file.Path)] = file
	}
	for _, file := range current.Coverage.Files {
		previous, ok := before[comparisonPath(file.Path)]
		if !ok || previous.Lines.Total == 0 || file.Lines.Total == 0 {
			continue
		}
		delta := file.Lines.Pct - previous.Lines.Pct
		if math.Abs(delta) < fileCoverageNoisePts {
			continue
		}
		change := model.CoverageChange{Path: file.Path, Language: file.Language, BeforePct: previous.Lines.Pct, AfterPct: file.Lines.Pct, DeltaPct: delta}
		if delta < 0 {
			regressions = append(regressions, change)
		} else {
			improvements = append(improvements, change)
		}
	}
	sort.SliceStable(regressions, func(i, j int) bool { return regressions[i].DeltaPct < regressions[j].DeltaPct })
	sort.SliceStable(improvements, func(i, j int) bool { return improvements[i].DeltaPct > improvements[j].DeltaPct })
	return capped(regressions, maxRankedEntries), capped(improvements, maxRankedEntries)
}

// Regression thresholds, in percentage points unless noted. The "high"
// variants escalate the finding severity.
const fileCoverageNoisePts = 0.1
const lineRegressionPts = -1
const lineRegressionHighPts = -5
const branchRegressionPts = -2
const branchRegressionHighPts = -10
const scoreRegression = -5
const scoreRegressionHigh = -10
const fileRegressionPts = -5
const durationRegressionMs = 1000
const durationRegressionRatio = 1.25
const categoryRegression = "regression"
const pointsDeltaFormat = "%.1f%% → %.1f%% (%+.1f points)"

func comparisonFindings(c *model.QualityComparison, current, baseline *model.Report) []model.QualityFinding {
	var out []model.QualityFinding
	if len(c.NewFailures) > 0 {
		out = append(out, model.QualityFinding{ID: "REG-001", Severity: severityCritical, Category: categoryRegression, Title: "New test failures versus baseline", Detail: "Tests that were not failing in the baseline now fail or error.", Evidence: fmt.Sprintf("%d new failure(s)", len(c.NewFailures)), Recommendation: "Treat new failures as the first regression gate; inspect the listed status transitions and failure details."})
	}
	if lines := c.LineCoveragePct; lines.Delta <= lineRegressionPts {
		severity := severityIf(lines.Delta <= lineRegressionHighPts, severityHigh, severityMedium)
		out = append(out, model.QualityFinding{ID: "REG-002", Severity: severity, Category: categoryRegression, Title: "Line coverage regressed", Detail: "Overall executable-line coverage is lower than the explicit baseline.", Evidence: fmt.Sprintf(pointsDeltaFormat, lines.Before, lines.After, lines.Delta), Recommendation: "Review per-file regressions and add tests for changed behavior before accepting a lower baseline."})
	}
	if branches := c.BranchCoveragePct; branchCoverageRegressed(c, current, baseline) {
		severity := severityIf(branches.Delta <= branchRegressionHighPts, severityHigh, severityMedium)
		out = append(out, model.QualityFinding{ID: "REG-006", Severity: severity, Category: categoryRegression, Title: "Branch coverage regressed", Detail: "Decision-path coverage is lower than the explicit baseline.", Evidence: fmt.Sprintf(pointsDeltaFormat, branches.Before, branches.After, branches.Delta), Recommendation: "Restore alternate, boundary, and error-path tests around the regressed decisions."})
	}
	if c.Score.Delta <= scoreRegression {
		severity := severityIf(c.Score.Delta <= scoreRegressionHigh, severityHigh, severityMedium)
		out = append(out, model.QualityFinding{ID: "REG-003", Severity: severity, Category: categoryRegression, Title: "Quality score regressed", Detail: "The weighted QA evidence is materially weaker than the baseline.", Evidence: fmt.Sprintf("%d → %d (%+d)", c.Score.Before, c.Score.After, c.Score.Delta), Recommendation: "Use the dimension deltas and new findings to restore the previous quality level."})
	}
	if durationRegressed(c.DurationMs) {
		// durationRegressed guarantees a positive baseline duration.
		increase := c.DurationMs.Delta / c.DurationMs.Before * 100
		out = append(out, model.QualityFinding{ID: "REG-004", Severity: severityMedium, Category: categoryRegression, Title: "Test duration regressed", Detail: "The total reported test duration increased materially.", Evidence: fmt.Sprintf("%.0f ms → %.0f ms (%+.1f%%)", c.DurationMs.Before, c.DurationMs.After, increase), Recommendation: "Inspect slow-test rankings and shared setup before normalizing the slower feedback loop."})
	}
	if len(c.CoverageRegressions) > 0 && c.LineCoveragePct.Delta > lineRegressionPts {
		out = append(out, model.QualityFinding{ID: "REG-005", Severity: severityMedium, Category: categoryRegression, Title: "File-level coverage regressions", Detail: "Overall coverage is stable, but one or more files lost meaningful coverage.", Evidence: fmt.Sprintf("%d regressed file(s)", len(c.CoverageRegressions)), Recommendation: "Review file-level deltas so aggregate improvements do not hide risk moving into critical files."})
	}
	return out
}

// branchCoverageRegressed requires branch data on both sides: a tool that
// stopped (or started) reporting branches is not a coverage regression.
func branchCoverageRegressed(c *model.QualityComparison, current, baseline *model.Report) bool {
	return current.Coverage.Summary.Branches.Total > 0 && baseline.Coverage.Summary.Branches.Total > 0 && c.BranchCoveragePct.Delta <= branchRegressionPts
}

func comparisonRegressed(c *model.QualityComparison, current, baseline *model.Report) bool {
	if len(c.NewFailures) > 0 || c.Score.Delta <= scoreRegression || c.LineCoveragePct.Delta <= lineRegressionPts {
		return true
	}
	if durationRegressed(c.DurationMs) || branchCoverageRegressed(c, current, baseline) {
		return true
	}
	for _, change := range c.CoverageRegressions {
		if change.DeltaPct <= fileRegressionPts {
			return true
		}
	}
	return false
}

func durationRegressed(delta model.FloatDelta) bool {
	return delta.Before > 0 && delta.Delta >= durationRegressionMs && delta.After/delta.Before >= durationRegressionRatio
}

func failureCount(r *model.Report) int { return r.Test.Summary.Failed + r.Test.Summary.Errors }
func isFailure(status string) bool {
	return status == model.StatusFailed || status == model.StatusError
}

func intDelta(before, after int) model.IntDelta {
	return model.IntDelta{Before: before, After: after, Delta: after - before}
}

func floatDelta(before, after float64) model.FloatDelta {
	return model.FloatDelta{Before: before, After: after, Delta: after - before}
}

func comparisonPath(path string) string {
	return strings.TrimPrefix(strings.ReplaceAll(path, "\\", "/"), "./")
}
