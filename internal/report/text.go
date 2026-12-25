package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Row caps and truncation widths for the stdout summary.
const (
	maxStdoutFailures    = 25
	maxStdoutFailureText = 200
	maxStdoutWorstFiles  = 5
	maxStdoutFindings    = 5
	maxStdoutFindingText = 100
)

// WriteStdout prints a concise, automation-friendly summary, modeled on the
// security-cli stdout layout (header, totals, per-language, failures, coverage).
func WriteStdout(r *model.Report, w io.Writer) {
	stdoutHeader(r, w)
	stdoutTrends(r.Quality, w)
	stdoutTotals(r, w)
	stdoutByLanguage(r, w)
	stdoutFailures(failedCases(r), w)
	stdoutLowestCoverage(r, w)
	stdoutFindings(r.Quality.Findings, w)
	for _, m := range r.Messages {
		fmt.Fprintf(w, "note: %s\n", m)
	}
}

func stdoutHeader(r *model.Report, w io.Writer) {
	fmt.Fprintf(w, "test-cli %s\n", r.ToolVersion)
	fmt.Fprintf(w, "root: %s\n", r.Root)
	writeProvenance(w, r, "source: %s\n", "languages: %s\n")
	fmt.Fprintf(w, "result: %s\n", outcomeOf(r.Test.Summary).label("PASS", "FAIL", "NO TESTS"))
	fmt.Fprintf(w, "quality: %d/100 (grade %s, %s risk; findings %d critical, %d high, %d medium)\n",
		r.Quality.Score, r.Quality.Grade, r.Quality.Risk, r.Quality.Summary.Critical, r.Quality.Summary.High, r.Quality.Summary.Medium)
}

// stdoutTrends prints the optional baseline, changed-code and history lines.
func stdoutTrends(q model.QualityReport, w io.Writer) {
	if c := q.Comparison; c != nil {
		status := "NO MATERIAL REGRESSION"
		if c.Regressed {
			status = "REGRESSED"
		}
		fmt.Fprintf(w, "baseline: %s (score %+d, line coverage %+.1fpt, failures %+d; new %d, resolved %d)\n",
			status, c.Score.Delta, c.LineCoveragePct.Delta, c.Failures.Delta, len(c.NewFailures), len(c.ResolvedFailures))
	}
	if changes := q.Changes; changes != nil {
		coverage := "n/a"
		if changes.CoverableLines > 0 {
			coverage = pct1(changes.CoveragePct)
		}
		fmt.Fprintf(w, "changes: %s vs %s (%d source files, %d changed lines, %d/%d executable lines covered; %d file(s) without evidence)\n",
			coverage, changes.Base, changes.SourceFilesChanged, changes.ChangedLines, changes.CoveredLines, changes.CoverableLines, changes.FilesWithoutCoverage)
	}
	if history := q.History; history != nil {
		fmt.Fprintf(w, "history: %d runs (%d flaky; score slope %+.2f/run, line coverage %+.2fpt/run, duration %+.0fms/run)\n",
			history.Runs, len(history.FlakyTests), history.QualityScore.Slope, history.LineCoveragePct.Slope, history.TestDurationMs.Slope)
	}
}

func stdoutTotals(r *model.Report, w io.Writer) {
	ts := r.Test.Summary
	fmt.Fprintf(w, "tests: %d (passed %d, failed %d, errors %d, skipped %d) in %.2fs\n",
		ts.Total, ts.Passed, ts.Failed, ts.Errors, ts.Skipped, ts.DurationMs/1000)
	cov := r.Coverage.Summary
	if cov.Lines.Total == 0 {
		return
	}
	fmt.Fprintf(w, "coverage: lines %s (%d/%d)", pct1(cov.Lines.Pct), cov.Lines.Covered, cov.Lines.Total)
	if cov.Branches.Total > 0 {
		fmt.Fprintf(w, ", branches %s (%d/%d)", pct1(cov.Branches.Pct), cov.Branches.Covered, cov.Branches.Total)
	}
	fmt.Fprintln(w)
}

// stdoutByLanguage prints the per-language breakdown of a polyglot run.
func stdoutByLanguage(r *model.Report, w io.Writer) {
	byLang := groupByLanguage(r)
	if len(byLang) <= 1 {
		return
	}
	fmt.Fprintln(w, "\nby language:")
	for _, l := range sortedKeys(byLang) {
		s := byLang[l]
		fmt.Fprintf(w, "- %-12s tests %d (failed %d) cov %s\n", l, s.tests.Total, s.tests.Failed+s.tests.Errors, pct1(s.linePct()))
	}
}

// cappedList describes a stdout list that shows only its first limit items.
type cappedList struct {
	heading    string
	limit      int
	moreFormat string // trailer taking the number of items left out
}

// stdoutCapped prints the heading, at most list.limit lines, then the trailer
// when items were left out. An empty list prints nothing.
func stdoutCapped[T any](w io.Writer, list cappedList, items []T, line func(T) string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprint(w, list.heading)
	for _, item := range items[:min(list.limit, len(items))] {
		fmt.Fprint(w, line(item))
	}
	if len(items) > list.limit {
		fmt.Fprintf(w, list.moreFormat, len(items)-list.limit)
	}
}

func stdoutFailures(fails []failedCase, w io.Writer) {
	list := cappedList{
		heading:    fmt.Sprintf("\nfailures (%d):\n", len(fails)),
		limit:      maxStdoutFailures,
		moreFormat: "  ... and %d more\n",
	}
	stdoutCapped(w, list, fails, func(fc failedCase) string {
		msg := fc.Case.Message
		if msg == "" {
			msg = strings.ToUpper(fc.Case.Status)
		}
		return fmt.Sprintf("  ✗ [%s] %s :: %s\n      %s\n", fc.Language, fc.Suite, fc.Case.Name, truncate(msg, maxStdoutFailureText))
	})
}

// stdoutLowestCoverage lists the least-covered files unless coverage is full.
func stdoutLowestCoverage(r *model.Report, w io.Writer) {
	worst := worstFiles(r.Coverage.Files, maxStdoutWorstFiles)
	if len(worst) == 0 || r.Coverage.Summary.Lines.Pct >= 100 {
		return
	}
	fmt.Fprintln(w, "\nlowest coverage:")
	for _, f := range worst {
		fmt.Fprintf(w, "  %-6s %s\n", pct1(f.Lines.Pct), f.Path)
	}
}

func stdoutFindings(findings []model.QualityFinding, w io.Writer) {
	list := cappedList{
		heading:    "\nquality findings:\n",
		limit:      maxStdoutFindings,
		moreFormat: "  ... and %d more (see report.json or insights.html)\n",
	}
	stdoutCapped(w, list, findings, func(finding model.QualityFinding) string {
		return fmt.Sprintf("  %-8s %-10s %s — %s\n", strings.ToUpper(finding.Severity), finding.ID, finding.Title, truncate(finding.Evidence, maxStdoutFindingText))
	})
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
