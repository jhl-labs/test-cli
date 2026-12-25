package report

import (
	"fmt"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

func markdownComparison(b *strings.Builder, r *model.Report) {
	c := r.Quality.Comparison
	if c == nil {
		return
	}
	b.WriteString("## Baseline comparison\n\n")
	state := "no material regression"
	if c.Regressed {
		state = "**regressed**"
	}
	fmt.Fprintf(b, "**Result:** %s &nbsp;·&nbsp; **Baseline generated:** %s\n\n", state, c.BaselineGeneratedAt.UTC().Format(timestampLayout))
	b.WriteString("| Metric | Baseline | Current | Delta |\n|---|---:|---:|---:|\n")
	fmt.Fprintf(b, "| Quality score | %d | %d | %+d |\n", c.Score.Before, c.Score.After, c.Score.Delta)
	fmt.Fprintf(b, "| Tests | %d | %d | %+d |\n", c.Tests.Before, c.Tests.After, c.Tests.Delta)
	fmt.Fprintf(b, "| Failures | %d | %d | %+d |\n", c.Failures.Before, c.Failures.After, c.Failures.Delta)
	fmt.Fprintf(b, "| Line coverage | %.1f%% | %.1f%% | %+.1f pt |\n", c.LineCoveragePct.Before, c.LineCoveragePct.After, c.LineCoveragePct.Delta)
	fmt.Fprintf(b, "| Branch coverage | %.1f%% | %.1f%% | %+.1f pt |\n", c.BranchCoveragePct.Before, c.BranchCoveragePct.After, c.BranchCoveragePct.Delta)
	fmt.Fprintf(b, "| Duration | %.0f ms | %.0f ms | %+.0f ms |\n\n", c.DurationMs.Before, c.DurationMs.After, c.DurationMs.Delta)
	markdownRows(b, "### New failures\n\n", c.NewFailures, markdownNewFailureRow)
	markdownRows(b, "### File coverage regressions\n\n| File | Baseline | Current | Delta |\n|---|---:|---:|---:|\n", c.CoverageRegressions, markdownCoverageRegressionRow)
}

func markdownChanges(b *strings.Builder, r *model.Report) {
	changes := r.Quality.Changes
	if changes == nil {
		return
	}
	b.WriteString("## Changed-code coverage\n\n")
	coverage := "N/A"
	if changes.CoverableLines > 0 {
		coverage = pct1(changes.CoveragePct)
	}
	fmt.Fprintf(b, "**Base:** `%s` &nbsp;·&nbsp; **Patch coverage:** %s &nbsp;·&nbsp; **Changed production lines:** %d across %d files\n\n", markdownInline(changes.Base), coverage, changes.ChangedLines, changes.SourceFilesChanged)
	b.WriteString("| File | Changed | Executable | Covered | Patch coverage | Uncovered changed lines | Unmapped |\n|---|---:|---:|---:|---:|---|---:|\n")
	for _, file := range changes.Files {
		b.WriteString(markdownChangedFileRow(file))
	}
	b.WriteString("\n> Patch coverage includes only changed executable production lines. Files without line-level coverage evidence are reported separately.\n\n")
}

func markdownHistory(b *strings.Builder, r *model.Report) {
	history := r.Quality.History
	if history == nil {
		return
	}
	b.WriteString("## Run history and flakiness\n\n")
	fmt.Fprintf(b, "**Window:** %d runs &nbsp;·&nbsp; **Flaky candidates:** %d\n\n", history.Runs, len(history.FlakyTests))
	b.WriteString("| Metric | First | Current | Delta | Slope / run | Direction |\n|---|---:|---:|---:|---:|---|\n")
	trends := []struct {
		format string
		metric model.TrendMetric
	}{
		{"| Quality score | %.0f | %.0f | %+.0f | %+.2f | %s |\n", history.QualityScore},
		{"| Line coverage | %.1f%% | %.1f%% | %+.1f pt | %+.2f pt | %s |\n", history.LineCoveragePct},
		{"| Duration | %.0f ms | %.0f ms | %+.0f ms | %+.0f ms | %s |\n", history.TestDurationMs},
		{"| Tests | %.0f | %.0f | %+.0f | %+.2f | %s |\n", history.Tests},
		{"| Failures | %.0f | %.0f | %+.0f | %+.2f | %s |\n\n", history.Failures},
	}
	for _, t := range trends {
		fmt.Fprintf(b, t.format, t.metric.First, t.metric.Last, t.metric.Delta, t.metric.Slope, t.metric.Direction)
	}
	markdownRows(b, "### Run samples\n\n| Generated | Score | Coverage | Tests | Failures | Duration |\n|---|---:|---:|---:|---:|---:|\n",
		history.Samples, func(sample model.HistorySample) string {
			return fmt.Sprintf("| %s | %d | %.1f%% | %d | %d | %.0f ms |\n", sample.GeneratedAt.UTC().Format("2006-01-02 15:04 UTC"), sample.QualityScore, sample.LineCoveragePct, sample.Tests, sample.Failures, sample.DurationMs)
		})
	markdownRows(b, "### Flaky candidates\n\n| Test | Status history | Observations | Pass / fail | Failure rate |\n|---|---|---:|---:|---:|\n",
		history.FlakyTests, func(test model.FlakyTest) string {
			return fmt.Sprintf("| `[%s] %s › %s` | %s | %d | %d / %d | %.1f%% |\n", markdownInline(test.Language), markdownInline(test.Suite), markdownInline(test.Name), markdownCell(strings.Join(test.RecentStatuses, " → ")), test.Observations, test.Passed, test.Failed, test.FlakeRatePct)
		})
	b.WriteString("> Flaky candidates require at least three observations and both passing and failing/error states.\n\n")
}

// --- row formatters ---

func markdownNewFailureRow(change model.TestChange) string {
	return fmt.Sprintf("- **[%s] %s › %s**: %s → %s\n", markdownText(change.Language), markdownText(change.Suite), markdownText(change.Name), markdownText(firstNonEmptyText(change.PreviousStatus, "new")), markdownText(change.CurrentStatus))
}

func markdownCoverageRegressionRow(change model.CoverageChange) string {
	return fmt.Sprintf("| `%s` | %.1f%% | %.1f%% | %+.1f pt |\n", markdownInline(change.Path), change.BeforePct, change.AfterPct, change.DeltaPct)
}

func markdownChangedFileRow(file model.ChangedFileCoverage) string {
	fileCoverage := "no line data"
	if file.CoverageReported {
		fileCoverage = pct1(file.CoveragePct)
	}
	lineNumbers := "—"
	if len(file.UncoveredLineNumbers) > 0 {
		lineNumbers = listedUncoveredLines(file.UncoveredLineNumbers)
		if file.UncoveredLines > min(maxListedUncoveredLines, len(file.UncoveredLineNumbers)) {
			lineNumbers += " …"
		}
	}
	return fmt.Sprintf("| `%s` | %d | %d | %d | %s | %s | %d |\n", markdownInline(file.Path), file.ChangedLines, file.CoverableLines, file.CoveredLines, fileCoverage, lineNumbers, file.UnmappedLines)
}
