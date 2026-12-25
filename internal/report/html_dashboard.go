package report

import (
	"github.com/jhl-labs/test-cli/internal/model"
)

type dashboardView struct {
	pageMeta
	Root        string
	Source      string // short commit with a dirty marker; empty when unknown
	Status      string // PASS / FAIL
	StatusClass string
	Languages   []string
	Test        model.TestSummary
	PassRate    string
	Coverage    model.CoverageSummary
	HasCoverage bool
	LineGrade   string
	LangRows    []langRow
	Failures    []failureRow
	WorstFiles  []fileRow
	Quality     model.QualityReport
	ScoreGrade  string
	TopFindings []model.QualityFinding
	Comparison  *model.QualityComparison
}

type langRow struct {
	Name     string
	Tests    int
	Failed   int
	Skipped  int
	CovPct   string
	CovGrade string
}

type failureRow struct {
	Language string
	Suite    string
	Name     string
	Message  string
	Detail   string
}

type fileRow struct {
	Path      string
	Label     string
	Slug      string
	Pct       string
	PctNum    float64
	Covered   int
	Total     int
	Uncovered int
	Branches  model.Metric
	Grade     string
	Weight    int
}

// maxDashboardWorstFiles and maxDashboardFindings bound the overview tables;
// the full lists live on the coverage and insights pages.
const (
	maxDashboardWorstFiles = 15
	maxDashboardFindings   = 5
)

// newFileRow projects a file's coverage onto the row shared by the dashboard
// and the coverage index.
func newFileRow(f model.FileCoverage) fileRow {
	return fileRow{
		Path:      f.Path,
		Slug:      slugFor(f.Path),
		Pct:       pct1(f.Lines.Pct),
		PctNum:    f.Lines.Pct,
		Covered:   f.Lines.Covered,
		Total:     f.Lines.Total,
		Uncovered: f.Lines.Total - f.Lines.Covered,
		Branches:  f.Branches,
		Grade:     gradeClass(f.Lines.Pct),
	}
}

func buildDashboard(r *model.Report) dashboardView {
	d := dashboardView{
		pageMeta:    newPageMeta(r),
		Root:        r.Root,
		Source:      SourceLabel(r.Source),
		Languages:   r.Languages,
		Test:        r.Test.Summary,
		PassRate:    pct1(r.Test.Summary.PassRate() * 100),
		Coverage:    r.Coverage.Summary,
		HasCoverage: r.Coverage.Summary.Lines.Total > 0,
		LineGrade:   gradeClass(r.Coverage.Summary.Lines.Pct),
		LangRows:    dashboardLangRows(r),
		Failures:    dashboardFailures(r),
		Quality:     r.Quality,
		ScoreGrade:  gradeClass(float64(r.Quality.Score)),
		TopFindings: r.Quality.Findings[:min(maxDashboardFindings, len(r.Quality.Findings))],
		Comparison:  r.Quality.Comparison,
	}
	outcome := outcomeOf(r.Test.Summary)
	d.Status = outcome.label("PASS", "FAIL", "NO TESTS")
	d.StatusClass = outcome.label("pass", "fail", "warn")
	for _, f := range worstFiles(r.Coverage.Files, maxDashboardWorstFiles) {
		d.WorstFiles = append(d.WorstFiles, newFileRow(f))
	}
	return d
}

func dashboardLangRows(r *model.Report) []langRow {
	var rows []langRow
	byLang := groupByLanguage(r)
	for _, l := range sortedKeys(byLang) {
		s := byLang[l]
		rows = append(rows, langRow{
			Name:     l,
			Tests:    s.tests.Total,
			Failed:   s.tests.Failed + s.tests.Errors,
			Skipped:  s.tests.Skipped,
			CovPct:   pct1(s.linePct()),
			CovGrade: gradeClass(s.linePct()),
		})
	}
	return rows
}

func dashboardFailures(r *model.Report) []failureRow {
	var rows []failureRow
	for _, fc := range failedCases(r) {
		rows = append(rows, failureRow{
			Language: fc.Language,
			Suite:    fc.Suite,
			Name:     fc.Case.Name,
			Message:  fc.Case.Message,
			Detail:   fc.Case.Detail,
		})
	}
	return rows
}
