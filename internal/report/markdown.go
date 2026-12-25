package report

import (
	"fmt"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Row caps for the Markdown tables that summarise long lists.
const (
	maxMarkdownWorstFiles  = 10
	maxMarkdownRiskFiles   = 10
	maxMarkdownSlowTests   = 10
	maxMarkdownFailureText = 300
)

// writeMarkdown renders report.md: status header, summary, quality
// assessment, then every optional analysis section the report carries.
func writeMarkdown(r *model.Report, path string) error {
	var b strings.Builder
	sections := []func(*strings.Builder, *model.Report){
		markdownHeader,
		markdownSummary,
		markdownQuality,
		markdownComparison,
		markdownChanges,
		markdownHistory,
		markdownByLanguage,
		markdownFailures,
		markdownCoverageTables,
		markdownRiskAndSlowTests,
		markdownStaticAnalysis,
	}
	for _, section := range sections {
		section(&b, r)
	}
	return writeFile(path, b.String())
}

// markdownRows writes heading (a section title and/or table header), one row
// per item and a closing blank line. An empty list writes nothing at all.
func markdownRows[T any](b *strings.Builder, heading string, items []T, row func(T) string) {
	if len(items) == 0 {
		return
	}
	b.WriteString(heading)
	for _, item := range items {
		b.WriteString(row(item))
	}
	b.WriteString("\n")
}

func markdownHeader(b *strings.Builder, r *model.Report) {
	badge := outcomeOf(r.Test.Summary).label("✅ passing", "❌ failing", "⚠️ no executable tests")
	b.WriteString("# Test Report\n\n")
	fmt.Fprintf(b, "**Status:** %s &nbsp;·&nbsp; **Tool:** `test-cli %s` &nbsp;·&nbsp; **Generated:** %s\n\n",
		badge, r.ToolVersion, r.GeneratedAt.UTC().Format(timestampLayout))
	writeProvenance(b, r, "**Source:** `%s`\n\n", "**Languages:** %s\n\n")
}

func markdownSummary(b *strings.Builder, r *model.Report) {
	ts := r.Test.Summary
	cov := r.Coverage.Summary
	b.WriteString("## Summary\n\n")
	b.WriteString("| Metric | Value |\n|---|---|\n")
	fmt.Fprintf(b, "| Tests | %d |\n", ts.Total)
	fmt.Fprintf(b, "| Passed | %d |\n", ts.Passed)
	fmt.Fprintf(b, "| Failed | %d |\n", ts.Failed)
	fmt.Fprintf(b, "| Errors | %d |\n", ts.Errors)
	fmt.Fprintf(b, "| Skipped | %d |\n", ts.Skipped)
	fmt.Fprintf(b, "| Pass rate | %s |\n", pct1(ts.PassRate()*100))
	fmt.Fprintf(b, "| Duration | %.2fs |\n", ts.DurationMs/1000)
	if cov.Lines.Total > 0 {
		fmt.Fprintf(b, "| Line coverage | %s (%d/%d) |\n", pct1(cov.Lines.Pct), cov.Lines.Covered, cov.Lines.Total)
	}
	if cov.Branches.Total > 0 {
		fmt.Fprintf(b, "| Branch coverage | %s (%d/%d) |\n", pct1(cov.Branches.Pct), cov.Branches.Covered, cov.Branches.Total)
	}
	b.WriteString("\n")
}

func markdownQuality(b *strings.Builder, r *model.Report) {
	q := r.Quality
	b.WriteString("## Quality assessment\n\n")
	fmt.Fprintf(b, "**Score:** %d/100 (grade **%s**) &nbsp;·&nbsp; **Risk:** %s &nbsp;·&nbsp; **Findings:** %d critical, %d high, %d medium\n\n",
		q.Score, q.Grade, q.Risk, q.Summary.Critical, q.Summary.High, q.Summary.Medium)
	b.WriteString("| Dimension | Score | Weight | Evidence |\n|---|---:|---:|---|\n")
	for _, d := range q.Dimensions {
		fmt.Fprintf(b, "| %s | %d/100 | %d%% | %s |\n", markdownCell(d.Name), d.Score, d.Weight, markdownCell(d.Detail))
	}
	b.WriteString("\n")
	markdownRows(b, "### Diagnostic findings\n\n| Severity | Rule | Finding | Evidence | Recommendation |\n|---|---|---|---|---|\n",
		q.Findings, func(f model.QualityFinding) string {
			return fmt.Sprintf("| %s | `%s` | %s | %s | %s |\n", markdownCell(strings.ToUpper(f.Severity)), markdownInline(f.ID), markdownCell(f.Title), markdownCell(f.Evidence), markdownCell(f.Recommendation))
		})
}

func markdownByLanguage(b *strings.Builder, r *model.Report) {
	byLang := groupByLanguage(r)
	markdownRows(b, "## By language\n\n| Language | Tests | Failed | Skipped | Line coverage |\n|---|---|---|---|---|\n",
		sortedKeys(byLang), func(l string) string {
			s := byLang[l]
			return fmt.Sprintf("| %s | %d | %d | %d | %s |\n", markdownCell(l), s.tests.Total, s.tests.Failed+s.tests.Errors, s.tests.Skipped, pct1(s.linePct()))
		})
}

func markdownFailures(b *strings.Builder, r *model.Report) {
	fails := failedCases(r)
	markdownRows(b, fmt.Sprintf("## Failures (%d)\n\n", len(fails)), fails, func(fc failedCase) string {
		line := fmt.Sprintf("- **[%s] %s › %s**\n", markdownText(fc.Language), markdownText(fc.Suite), markdownText(fc.Case.Name))
		if fc.Case.Message != "" {
			line += fmt.Sprintf("  - %s\n", markdownText(truncate(fc.Case.Message, maxMarkdownFailureText)))
		}
		return line
	})
}

func markdownCoverageTables(b *strings.Builder, r *model.Report) {
	markdownRows(b, "## Lowest coverage files\n\n| File | Line coverage |\n|---|---|\n",
		worstFiles(r.Coverage.Files, maxMarkdownWorstFiles), func(f model.FileCoverage) string {
			return fmt.Sprintf("| `%s` | %s |\n", markdownInline(f.Path), pct1(f.Lines.Pct))
		})
	markdownRows(b, "## Coverage risk hotspots\n\n| File | Risk | Coverage | Uncovered lines |\n|---|---|---:|---:|\n",
		r.Quality.CoverageHotspots, func(h model.CoverageHotspot) string {
			return fmt.Sprintf("| `%s` | %s | %s | %d |\n", markdownInline(h.Path), markdownCell(h.Risk), pct1(h.CoveragePct), h.UncoveredLines)
		})
}

func markdownRiskAndSlowTests(b *strings.Builder, r *model.Report) {
	if r.Risk != nil {
		files := r.Risk.Files[:min(maxMarkdownRiskFiles, len(r.Risk.Files))]
		heading := fmt.Sprintf("## Risk hotspots (churn x complexity x coverage gap, last %s)\n\n", r.Risk.Base) +
			"| File | Churn | Complexity | Coverage | Risk score |\n|---|---:|---:|---:|---:|\n"
		markdownRows(b, heading, files, func(f model.RiskFile) string {
			return fmt.Sprintf("| `%s` | %d | %d | %s | %.2f |\n", markdownInline(f.Path), f.Churn, f.Complexity, pct1(f.CoveragePct), f.RiskScore)
		})
	}
	slow := r.Quality.SlowTests[:min(maxMarkdownSlowTests, len(r.Quality.SlowTests))]
	markdownRows(b, "## Slow tests (current run)\n\n| Test | Suite | Duration |\n|---|---|---:|\n",
		slow, func(h model.TestHotspot) string {
			return fmt.Sprintf("| `%s` | %s | %.0f ms |\n", markdownInline(h.Name), markdownCell(h.Suite), h.DurationMs)
		})
}

func markdownStaticAnalysis(b *strings.Builder, r *model.Report) {
	st := r.Quality.Static
	if st.SourceFiles+st.TestFiles <= 0 {
		return
	}
	b.WriteString("## Static test-code analysis\n\n")
	fmt.Fprintf(b, "Source: %d files / %d non-empty LOC · Tests: %d files / %d non-empty LOC · Test/source ratio: %.2f\n\n", st.SourceFiles, st.SourceLines, st.TestFiles, st.TestLines, st.TestToSourceRatio)
	markdownRows(b, "| Rule | Location | Signal |\n|---|---|---|\n", st.Smells, func(smell model.StaticSmell) string {
		return fmt.Sprintf("| `%s` | `%s:%d` | %s |\n", markdownInline(smell.Rule), markdownInline(smell.Path), smell.Line, markdownCell(smell.Message))
	})
}

func markdownText(s string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;",
		"\\", "\\\\", "*", "\\*", "_", "\\_", "`", "\\`",
		"[", "\\[", "]", "\\]", "\r", "", "\n", " ",
	)
	return replacer.Replace(s)
}

func markdownCell(s string) string {
	s = markdownText(s)
	return strings.ReplaceAll(s, "|", "\\|")
}

func markdownInline(s string) string {
	// Backslash escaping is not interpreted inside Markdown code spans, so use
	// an entity to keep an artifact-supplied backtick from closing the span.
	return strings.ReplaceAll(markdownCell(s), "\\`", "&#96;")
}
