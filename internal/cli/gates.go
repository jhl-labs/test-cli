package cli

import (
	"fmt"
	"io"

	"github.com/jhl-labs/test-cli/internal/model"
)

// gateThresholds are the pass/fail gates applied after reports are rendered.
// A zero value disables the corresponding gate.
type gateThresholds struct {
	failUnder        float64
	failQuality      int
	failDiffCoverage float64
	failOnRegression bool
	failOnFlaky      bool
}

func percentInRange(value float64) bool {
	return value >= 0 && value <= maxPercent
}

// inRange reports whether every percentage/score threshold lies within 0-100.
func (g gateThresholds) inRange() bool {
	return percentInRange(g.failUnder) && percentInRange(float64(g.failQuality)) && percentInRange(g.failDiffCoverage)
}

// gateEvidence is the optional evidence some gates depend on.
type gateEvidence struct {
	baseline string
	history  []string
	diffBase string
}

// minHistoryReportsForFlakyGate is the number of distinct prior reports that
// --fail-on-flaky needs in addition to the current run.
const minHistoryReportsForFlakyGate = 2

// checkPrerequisites verifies that every enabled gate has the evidence it
// needs. configurable adds the hint that the evidence may also come from the
// project config (run/ingest/analyze) rather than only from flags (report).
func (g gateThresholds) checkPrerequisites(evidence gateEvidence, configurable bool) error {
	hint := func(key string) string {
		if !configurable {
			return ""
		}
		return " (or config " + key + ")"
	}
	switch {
	case g.failOnRegression && evidence.baseline == "":
		return fmt.Errorf("--fail-on-regression requires --baseline%s", hint("baseline"))
	case g.failOnFlaky && len(evidence.history) < minHistoryReportsForFlakyGate:
		return fmt.Errorf("--fail-on-flaky requires at least two --history reports%s", hint("history"))
	case g.failDiffCoverage > 0 && evidence.diffBase == "":
		return fmt.Errorf("--fail-diff-coverage requires --diff-base%s", hint("diffBase"))
	}
	return nil
}

// gateCheck returns a diagnostic when its gate fails and "" when it passes.
type gateCheck func(rep *model.Report, g gateThresholds) string

// gateExitCode applies the test + coverage gates and returns the exit code.
func gateExitCode(rep *model.Report, g gateThresholds, stderr io.Writer) int {
	if !rep.Test.Summary.Passing() {
		return ExitTestFailure
	}
	for _, check := range []gateCheck{coverageGate, qualityGate, diffCoverageGate, regressionGate, flakyGate} {
		if message := check(rep, g); message != "" {
			fmt.Fprintf(stderr, "test-cli: %s\n", message)
			return ExitTestFailure
		}
	}
	return ExitOK
}

func coverageGate(rep *model.Report, g gateThresholds) string {
	lines := rep.Coverage.Summary.Lines
	switch {
	case g.failUnder <= 0:
		return ""
	case lines.Total == 0:
		return fmt.Sprintf("line coverage is unavailable; threshold %.1f%% cannot be satisfied", g.failUnder)
	case lines.Pct < g.failUnder:
		return fmt.Sprintf("line coverage %.1f%% is below threshold %.1f%%", lines.Pct, g.failUnder)
	}
	return ""
}

func qualityGate(rep *model.Report, g gateThresholds) string {
	if g.failQuality > 0 && rep.Quality.Score < g.failQuality {
		return fmt.Sprintf("quality score %d is below threshold %d", rep.Quality.Score, g.failQuality)
	}
	return ""
}

func diffCoverageGate(rep *model.Report, g gateThresholds) string {
	changes := rep.Quality.Changes
	if g.failDiffCoverage <= 0 || changes == nil || changes.SourceFilesChanged <= 0 {
		return ""
	}
	if changes.FilesWithoutCoverage > 0 {
		return fmt.Sprintf("%d changed source file(s) lack line-level coverage evidence", changes.FilesWithoutCoverage)
	}
	if changes.CoverableLines > 0 && changes.CoveragePct < g.failDiffCoverage {
		return fmt.Sprintf("changed-line coverage %.1f%% is below threshold %.1f%%", changes.CoveragePct, g.failDiffCoverage)
	}
	return ""
}

func regressionGate(rep *model.Report, g gateThresholds) string {
	if g.failOnRegression && rep.Quality.Comparison != nil && rep.Quality.Comparison.Regressed {
		return "quality regressed against the baseline report"
	}
	return ""
}

func flakyGate(rep *model.Report, g gateThresholds) string {
	history := rep.Quality.History
	if g.failOnFlaky && history != nil && len(history.FlakyTests) > 0 {
		return fmt.Sprintf("%d flaky test candidate(s) found across %d runs", len(history.FlakyTests), history.Runs)
	}
	return ""
}
