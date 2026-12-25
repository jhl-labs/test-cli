package analysis

import (
	"crypto/sha256"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// AnalyzeHistory attaches multi-run trends and conservative flaky-test
// candidates. Historical reports should be normalized and evaluated with the
// current scoring rules before this function is called.
func AnalyzeHistory(current *model.Report, historical []*model.Report) {
	runs := orderedHistory(current, historical)
	history := &model.QualityHistory{Runs: len(runs)}
	if len(runs) > 0 {
		history.WindowStart = runs[0].GeneratedAt
		history.WindowEnd = runs[len(runs)-1].GeneratedAt
	}
	var scores, coverage, durations, tests, failures []float64
	for _, run := range runs {
		failed := failureCount(run)
		history.Samples = append(history.Samples, model.HistorySample{
			GeneratedAt: run.GeneratedAt, QualityScore: run.Quality.Score,
			LineCoveragePct: run.Coverage.Summary.Lines.Pct,
			Tests:           run.Test.Summary.Total, Failures: failed,
			DurationMs: run.Test.Summary.DurationMs,
		})
		scores = append(scores, float64(run.Quality.Score))
		coverage = append(coverage, run.Coverage.Summary.Lines.Pct)
		durations = append(durations, run.Test.Summary.DurationMs)
		tests = append(tests, float64(run.Test.Summary.Total))
		failures = append(failures, float64(failed))
	}
	history.QualityScore = trendMetric(scores, 0.25)
	history.LineCoveragePct = trendMetric(coverage, 0.1)
	history.TestDurationMs = trendMetric(durations, 10)
	history.Tests = trendMetric(tests, 0.1)
	history.Failures = trendMetric(failures, 0.1)
	history.FlakyTests = flakyTests(runs)
	current.Quality.History = history

	replaceDerivedFindings(&current.Quality, historyFindings(history), prefixFlaky, prefixTrend)
}

func orderedHistory(current *model.Report, historical []*model.Report) []*model.Report {
	runs := make([]*model.Report, 0, len(historical)+1)
	seen := map[string]bool{}
	for _, report := range historical {
		if report == nil {
			continue
		}
		key := historyKey(report)
		if seen[key] || key == historyKey(current) {
			continue
		}
		seen[key] = true
		runs = append(runs, report)
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].GeneratedAt.Before(runs[j].GeneratedAt) })
	return append(runs, current)
}

func historyKey(report *model.Report) string {
	var observation strings.Builder
	fmt.Fprintf(&observation, "%s|%s|%d|%d|%.6f|%d|%.6f", report.GeneratedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"), report.Root, report.Test.Summary.Total, failureCount(report), report.Test.Summary.DurationMs, report.Coverage.Summary.Lines.Total, report.Coverage.Summary.Lines.Pct)
	states := testStatuses(report)
	for _, key := range sortedKeys(states) {
		fmt.Fprintf(&observation, "|%q=%s", key, states[key].status)
	}
	digest := sha256.Sum256([]byte(observation.String()))
	return fmt.Sprintf("%x", digest[:])
}

func trendMetric(values []float64, stableEpsilon float64) model.TrendMetric {
	if len(values) == 0 {
		return model.TrendMetric{Direction: trendStable}
	}
	metric := model.TrendMetric{First: values[0], Last: values[len(values)-1], Slope: leastSquaresSlope(values), Direction: trendStable}
	metric.Delta = metric.Last - metric.First
	switch {
	case metric.Slope > stableEpsilon:
		metric.Direction = "increasing"
	case metric.Slope < -stableEpsilon:
		metric.Direction = "decreasing"
	}
	return metric
}

// leastSquaresSlope fits value = a + slope*index and returns the slope; it is
// 0 for fewer than two samples.
func leastSquaresSlope(values []float64) float64 {
	n := float64(len(values))
	var sumX, sumY, sumXY, sumXX float64
	for i, value := range values {
		x := float64(i)
		sumX += x
		sumY += value
		sumXY += x * value
		sumXX += x * x
	}
	denominator := n*sumXX - sumX*sumX
	if denominator == 0 {
		return 0
	}
	return (n*sumXY - sumX*sumY) / denominator
}

// Trend thresholds; trends need at least minTrendRuns observations.
const trendStable = "stable"
const minTrendRuns = 3
const coverageTrendSlope = -0.5
const scoreTrendSlope = -1
const scoreTrendDelta = -3
const testCountTrendMinimum = 10
const testCountDropFloor = 5
const testCountDropShare = 0.2
const categoryTrend = "trend"

func historyFindings(history *model.QualityHistory) []model.QualityFinding {
	if history == nil || history.Runs < 2 {
		return nil
	}
	out := flakyFindings(history)
	if history.Runs >= minTrendRuns {
		out = append(out, trendFindings(history)...)
	}
	return out
}

// trendFindings reports sustained declines; the caller guarantees enough runs
// for a trend to be meaningful.
func trendFindings(history *model.QualityHistory) []model.QualityFinding {
	var out []model.QualityFinding
	if lines := history.LineCoveragePct; lines.Slope <= coverageTrendSlope && lines.Delta <= lineRegressionPts {
		severity := severityIf(lines.Delta <= lineRegressionHighPts, severityHigh, severityMedium)
		out = append(out, model.QualityFinding{ID: "TREND-001", Severity: severity, Category: categoryTrend, Title: "Line coverage is trending down", Detail: "The least-squares trend and first-to-current movement both show declining coverage.", Evidence: fmt.Sprintf("%+.2f points/run; %.1f%% → %.1f%%", lines.Slope, lines.First, lines.Last), Recommendation: "Stop baseline erosion and prioritize persistent file-level hotspots before adding broad low-value tests."})
	}
	if score := history.QualityScore; score.Slope <= scoreTrendSlope && score.Delta <= scoreTrendDelta {
		out = append(out, model.QualityFinding{ID: "TREND-002", Severity: severityMedium, Category: categoryTrend, Title: "Quality score is trending down", Detail: "Multiple QA dimensions are weakening across the observed run window.", Evidence: fmt.Sprintf("%+.2f score/run; %.0f → %.0f", score.Slope, score.First, score.Last), Recommendation: "Inspect dimension history and recurring findings instead of accepting each small regression independently."})
	}
	if duration := history.TestDurationMs; durationTrendingUp(duration) {
		out = append(out, model.QualityFinding{ID: "TREND-003", Severity: severityMedium, Category: categoryPerformance, Title: "Test duration is trending up", Detail: "The feedback loop is materially slower across the observed run window.", Evidence: fmt.Sprintf("%.0f ms → %.0f ms (%+.0f ms)", duration.First, duration.Last, duration.Delta), Recommendation: "Use per-test duration history and current slow-test rankings to find accumulating setup or I/O cost."})
	}
	if tests := history.Tests; tests.First >= testCountTrendMinimum && tests.Delta <= -math.Max(testCountDropFloor, tests.First*testCountDropShare) {
		out = append(out, model.QualityFinding{ID: "TREND-004", Severity: severityMedium, Category: categoryTrend, Title: "Reported test count declined", Detail: "A substantial part of the previously observed suite is no longer present in the report.", Evidence: fmt.Sprintf("%.0f → %.0f tests", tests.First, tests.Last), Recommendation: "Confirm that tests were intentionally consolidated rather than excluded by discovery, filters, or focused-test markers."})
	}
	return out
}

func durationTrendingUp(duration model.TrendMetric) bool {
	return duration.First > 0 && duration.Delta >= durationRegressionMs && duration.Last/duration.First >= durationRegressionRatio
}
