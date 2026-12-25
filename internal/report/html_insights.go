package report

import (
	"fmt"
	"math"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

type insightsView struct {
	pageMeta
	Quality              model.QualityReport
	ScoreGrade           string
	StaticRatio          string
	SlowTests            []slowTestRow
	CoverageHotspots     []coverageRiskRow
	RiskPoints           []riskPoint
	HasStaticAnalysis    bool
	BaselineAt           string
	CoverageRegressions  []comparisonCoverageRow
	CoverageImprovements []comparisonCoverageRow
	HistorySamples       []historySampleRow
	ChangeFiles          []changeFileRow
	RiskBase             string
	RiskFiles            []riskFileRow
}

type riskFileRow struct {
	model.RiskFile
	Slug  string
	Grade string
	Score string
}

type slowTestRow struct {
	model.TestHotspot
	Duration string
	Heat     int
}

type coverageRiskRow struct {
	model.CoverageHotspot
	Slug  string
	Grade string
}

type riskPoint struct {
	Path   string
	Slug   string
	Risk   string
	Left   float64
	Bottom float64
	Size   int
}

type comparisonCoverageRow struct {
	model.CoverageChange
	Slug string
}

type historySampleRow struct {
	model.HistorySample
	Generated string
	Duration  string
}

type changeFileRow struct {
	model.ChangedFileCoverage
	Slug           string
	Grade          string
	UncoveredText  string
	FirstUncovered int
	MapWeight      int
}

// Presentation bounds for the insights page widgets.
const (
	// maxListedUncoveredLines caps the changed-line numbers spelled out per file.
	maxListedUncoveredLines = 12
	// maxChangeMapWeight caps a changed file's tile size in the patch map.
	maxChangeMapWeight = 8
	// slowTestHeatLevels is the number of non-zero heat classes for slow tests.
	slowTestHeatLevels = 4
	// Risk-map bubbles sit between riskMapFloorPct and floor+span percent of
	// the plot height and grow from riskPointMinPx by at most riskPointGrowPx.
	riskMapFloorPct = 5.0
	riskMapSpanPct  = 85
	riskPointMinPx  = 10
	riskPointGrowPx = 14
)

func buildInsights(r *model.Report) insightsView {
	v := insightsView{
		pageMeta:          newPageMeta(r),
		Quality:           r.Quality,
		ScoreGrade:        gradeClass(float64(r.Quality.Score)),
		StaticRatio:       fmt2(r.Quality.Static.TestToSourceRatio),
		HasStaticAnalysis: r.Quality.Static.SourceFiles+r.Quality.Static.TestFiles > 0,
		HistorySamples:    historySampleRows(r.Quality.History),
		ChangeFiles:       changeFileRows(r.Quality.Changes),
		SlowTests:         slowTestRows(r.Quality.SlowTests),
		CoverageHotspots:  mapRows(r.Quality.CoverageHotspots, newCoverageRiskRow),
		RiskPoints:        riskPoints(r.Quality.CoverageHotspots),
	}
	if comparison := r.Quality.Comparison; comparison != nil {
		v.BaselineAt = comparison.BaselineGeneratedAt.UTC().Format(timestampLayout)
		v.CoverageRegressions = mapRows(comparison.CoverageRegressions, newComparisonCoverageRow)
		v.CoverageImprovements = mapRows(comparison.CoverageImprovements, newComparisonCoverageRow)
	}
	if r.Risk != nil {
		v.RiskBase = r.Risk.Base
		v.RiskFiles = mapRows(r.Risk.Files, func(f model.RiskFile) riskFileRow {
			return riskFileRow{RiskFile: f, Slug: slugFor(f.Path), Grade: gradeClass(f.CoveragePct), Score: fmt2(f.RiskScore)}
		})
	}
	return v
}

// mapRows projects each item onto its view row. An empty input yields nil so
// templates see "no rows" rather than an empty table.
func mapRows[T, R any](items []T, row func(T) R) []R {
	var rows []R
	for _, item := range items {
		rows = append(rows, row(item))
	}
	return rows
}

func newComparisonCoverageRow(change model.CoverageChange) comparisonCoverageRow {
	return comparisonCoverageRow{CoverageChange: change, Slug: slugFor(change.Path)}
}

func historySampleRows(history *model.QualityHistory) []historySampleRow {
	if history == nil {
		return nil
	}
	return mapRows(history.Samples, func(sample model.HistorySample) historySampleRow {
		return historySampleRow{
			HistorySample: sample,
			Generated:     sample.GeneratedAt.UTC().Format("Jan 02 15:04"),
			Duration:      durationText(sample.DurationMs),
		}
	})
}

func changeFileRows(changes *model.ChangeAnalysis) []changeFileRow {
	if changes == nil {
		return nil
	}
	return mapRows(changes.Files, newChangeFileRow)
}

func newChangeFileRow(file model.ChangedFileCoverage) changeFileRow {
	row := changeFileRow{
		ChangedFileCoverage: file,
		Slug:                slugFor(firstNonEmptyText(file.CoveragePath, file.Path)),
		Grade:               gradeClass(file.CoveragePct),
		MapWeight:           max(1, min(maxChangeMapWeight, int(math.Ceil(math.Sqrt(float64(file.ChangedLines)))))),
	}
	if listed := len(file.UncoveredLineNumbers); listed > 0 {
		row.FirstUncovered = file.UncoveredLineNumbers[0]
		row.UncoveredText = listedUncoveredLines(file.UncoveredLineNumbers)
		if listed > maxListedUncoveredLines || file.UncoveredLines > listed {
			row.UncoveredText += " …"
		}
	}
	return row
}

// listedUncoveredLines spells out the first uncovered changed lines as
// "L3, L9, …" up to maxListedUncoveredLines entries; callers append the
// ellipsis according to their own notion of "more".
func listedUncoveredLines(numbers []int) string {
	limit := min(maxListedUncoveredLines, len(numbers))
	parts := make([]string, 0, limit)
	for _, line := range numbers[:limit] {
		parts = append(parts, fmt.Sprintf("L%d", line))
	}
	return strings.Join(parts, ", ")
}

// slowTestRows grades each slow test into a heat class relative to the
// slowest one.
func slowTestRows(tests []model.TestHotspot) []slowTestRow {
	maxDuration := 0.0
	for _, test := range tests {
		maxDuration = math.Max(maxDuration, test.DurationMs)
	}
	var rows []slowTestRow
	for _, test := range tests {
		heat := 0
		if maxDuration > 0 {
			heat = min(slowTestHeatLevels, int(math.Ceil(test.DurationMs/maxDuration*slowTestHeatLevels)))
		}
		rows = append(rows, slowTestRow{TestHotspot: test, Duration: durationText(test.DurationMs), Heat: heat})
	}
	return rows
}

func newCoverageRiskRow(h model.CoverageHotspot) coverageRiskRow {
	return coverageRiskRow{CoverageHotspot: h, Slug: slugFor(h.Path), Grade: gradeClass(h.CoveragePct)}
}

// riskPoints places each coverage hotspot on the risk map: coverage on the x
// axis, log-scaled uncovered lines on the y axis and as the bubble size.
func riskPoints(hotspots []model.CoverageHotspot) []riskPoint {
	maxUncovered := 0
	for _, h := range hotspots {
		maxUncovered = max(maxUncovered, h.UncoveredLines)
	}
	var points []riskPoint
	for _, h := range hotspots {
		bottom := riskMapFloorPct
		if maxUncovered > 0 {
			bottom += math.Log1p(float64(h.UncoveredLines)) / math.Log1p(float64(maxUncovered)) * riskMapSpanPct
		}
		size := riskPointMinPx + min(riskPointGrowPx, int(math.Sqrt(float64(h.UncoveredLines))))
		points = append(points, riskPoint{Path: h.Path, Slug: slugFor(h.Path), Risk: h.Risk, Left: h.CoveragePct, Bottom: bottom, Size: size})
	}
	return points
}

func durationText(ms float64) string {
	if ms >= 1000 {
		return fmt2(ms/1000) + " s"
	}
	return fmt.Sprintf("%.0f ms", ms)
}

func fmt2(v float64) string { return fmt.Sprintf("%.2f", v) }
