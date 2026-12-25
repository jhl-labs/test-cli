package analysis

import (
	"math"
	"sort"

	"github.com/jhl-labs/test-cli/internal/model"
)

// maxRankedEntries caps every ranked list embedded in the report.
const maxRankedEntries = 25

// A slow outlier is slower than both an absolute floor and a multiple of
// the run's median test duration.
const slowOutlierFloorMs = 1000
const slowOutlierMedianFactor = 3
const minSlowOutlierSamples = 3

// capped returns at most limit leading items.
func capped[T any](items []T, limit int) []T {
	if len(items) > limit {
		return items[:limit]
	}
	return items
}

// positiveDurations lists the duration of every test that reported one.
func positiveDurations(r *model.Report) []float64 {
	var durations []float64
	for _, suite := range r.Test.Suites {
		for _, tc := range suite.Cases {
			if tc.DurationMs > 0 {
				durations = append(durations, tc.DurationMs)
			}
		}
	}
	return durations
}

func slowTests(r *model.Report) []model.TestHotspot {
	var out []model.TestHotspot
	for _, suite := range r.Test.Suites {
		for _, tc := range suite.Cases {
			if tc.DurationMs <= 0 {
				continue
			}
			out = append(out, model.TestHotspot{Language: suite.Language, Suite: suite.Name, Name: tc.Name, Status: tc.Status, DurationMs: tc.DurationMs})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].DurationMs > out[j].DurationMs })
	return capped(out, maxRankedEntries)
}

func slowOutliers(r *model.Report) (int, float64) {
	durations := positiveDurations(r)
	if len(durations) < minSlowOutlierSamples {
		return 0, 0
	}
	sort.Float64s(durations)
	median := durations[len(durations)/2]
	threshold := math.Max(slowOutlierFloorMs, median*slowOutlierMedianFactor)
	count := 0
	for _, d := range durations {
		if d > threshold {
			count++
		}
	}
	return count, threshold
}

func coverageHotspots(r *model.Report) []model.CoverageHotspot {
	var out []model.CoverageHotspot
	for _, f := range r.Coverage.Files {
		uncovered := f.Lines.Total - f.Lines.Covered
		if f.Lines.Total == 0 || uncovered <= 0 {
			continue
		}
		out = append(out, model.CoverageHotspot{Path: f.Path, Language: f.Language, CoveragePct: f.Lines.Pct, UncoveredLines: uncovered, Risk: hotspotRisk(f.Lines.Pct, uncovered)})
	}
	sort.SliceStable(out, func(i, j int) bool { return hotspotBefore(out[i], out[j]) })
	return capped(out, maxRankedEntries)
}

// hotspotRisk grades a partially covered file by how little of it is covered
// and how many lines that leaves exposed.
func hotspotRisk(coveragePct float64, uncovered int) string {
	switch {
	case coveragePct < 50 && uncovered >= 20:
		return severityHigh
	case coveragePct < 75 || uncovered >= 50:
		return severityMedium
	default:
		return severityLow
	}
}

func hotspotBefore(a, b model.CoverageHotspot) bool {
	if ra, rb := riskRank(a.Risk), riskRank(b.Risk); ra != rb {
		return ra < rb
	}
	if a.UncoveredLines != b.UncoveredLines {
		return a.UncoveredLines > b.UncoveredLines
	}
	return a.Path < b.Path
}

func riskRank(risk string) int {
	switch risk {
	case severityHigh:
		return 0
	case severityMedium:
		return 1
	default:
		return 2
	}
}
