package analysis

import (
	"fmt"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Finding severities, most to least urgent.
const severityCritical = "critical"
const severityHigh = "high"
const severityMedium = "medium"
const severityLow = "low"
const severityInfo = "info"

// Finding categories shared by several rules.
const categoryReliability = "reliability"
const categoryCoverage = "coverage"
const categoryRisk = "risk"
const categoryPerformance = "performance"
const categoryTestDesign = "test-design"
const categoryStaticAnalysis = "static-analysis"

// severityIf returns raised when the escalation condition holds, else normal.
func severityIf(escalate bool, raised, normal string) string {
	if escalate {
		return raised
	}
	return normal
}

func findings(r *model.Report, q model.QualityReport) []model.QualityFinding {
	var out []model.QualityFinding
	out = append(out, reliabilityFindings(r.Test.Summary)...)
	out = append(out, coverageFindings(r.Coverage.Summary)...)
	out = append(out, hotspotFindings(r, q)...)
	out = append(out, testDesignFindings(r, q.Static)...)
	out = append(out, assertionFindings(q.Static.TestMappings)...)
	out = append(out, smellFindings(q.Static.Smells)...)
	sortFindings(out)
	return out
}

// Reliability thresholds. Like every diagnostic threshold in this package
// they prioritize work; the CLI enforces gates separately.
const criticalFailureCount = 5
const criticalPassRate = 0.9
const skipRatioWarnPct = 10
const skipRatioHighPct = 25

func reliabilityFindings(ts model.TestSummary) []model.QualityFinding {
	var out []model.QualityFinding
	if ts.Total-ts.Skipped <= 0 {
		out = append(out, noExecutableTestsFinding(ts))
	}
	if ts.Errors > 0 {
		out = append(out, model.QualityFinding{ID: "TEST-002", Severity: severityCritical, Category: categoryReliability, Title: "Test execution errors", Detail: "Tests could not complete normally, so the run is not a reliable quality signal.", Evidence: fmt.Sprintf("%d error(s)", ts.Errors), Recommendation: "Fix setup, fixture, or environment errors before interpreting other quality metrics."})
	}
	if ts.Failed > 0 {
		severity := severityIf(ts.Failed >= criticalFailureCount || ts.PassRate() < criticalPassRate, severityCritical, severityHigh)
		out = append(out, model.QualityFinding{ID: "TEST-003", Severity: severity, Category: categoryReliability, Title: "Failing tests", Detail: "Expected behavior is contradicted by the current test run.", Evidence: fmt.Sprintf("%d failed of %d total", ts.Failed, ts.Total), Recommendation: "Start with the failure details and fix deterministic failures before expanding coverage."})
	}
	if ts.Total == 0 {
		return out
	}
	if skipPct := float64(ts.Skipped) / float64(ts.Total) * 100; skipPct >= skipRatioWarnPct {
		severity := severityIf(skipPct >= skipRatioHighPct, severityHigh, severityMedium)
		out = append(out, model.QualityFinding{ID: "TEST-004", Severity: severity, Category: "hygiene", Title: "High skipped-test ratio", Detail: "Skipped tests reduce the behavior actually checked by this run.", Evidence: fmt.Sprintf("%d/%d skipped (%.1f%%)", ts.Skipped, ts.Total, skipPct), Recommendation: "Review every skip, record an owner/reason, and fail CI on expired temporary skips."})
	}
	return out
}

func noExecutableTestsFinding(ts model.TestSummary) model.QualityFinding {
	detail := "The report contains no normalized test cases."
	evidence := "test.summary.total = 0"
	if ts.Total > 0 {
		detail = "Every reported test was skipped, so no behavior was checked."
		evidence = fmt.Sprintf("%d/%d tests skipped", ts.Skipped, ts.Total)
	}
	return model.QualityFinding{ID: "TEST-001", Severity: severityCritical, Category: categoryReliability, Title: "No executable test results", Detail: detail, Evidence: evidence, Recommendation: "Produce executable JUnit or go test -json results and make the full test command part of the required CI path."}
}

// Recommended coverage targets, in percent.
const lineCoverageTargetPct = 80
const lineCoverageHighPct = 60
const branchCoverageTarget = 70

func coverageFindings(cov model.CoverageSummary) []model.QualityFinding {
	var out []model.QualityFinding
	if finding, ok := lineCoverageFinding(cov.Lines); ok {
		out = append(out, finding)
	}
	if finding, ok := branchCoverageFinding(cov.Branches); ok {
		out = append(out, finding)
	}
	return out
}

func lineCoverageFinding(lines model.Metric) (model.QualityFinding, bool) {
	if lines.Total == 0 {
		return model.QualityFinding{ID: "COV-001", Severity: severityHigh, Category: categoryCoverage, Title: "Line coverage is not measured", Detail: "Passing tests alone do not show which production paths were exercised.", Evidence: "coverage.summary.lines.total = 0", Recommendation: "Enable the native coverage reporter and ingest Cobertura, LCOV, JaCoCo, or Go coverage output."}, true
	}
	if lines.Pct >= lineCoverageTargetPct {
		return model.QualityFinding{}, false
	}
	severity := severityIf(lines.Pct < lineCoverageHighPct, severityHigh, severityMedium)
	return model.QualityFinding{ID: "COV-002", Severity: severity, Category: categoryCoverage, Title: "Line coverage below the recommended target", Detail: "A material share of executable lines was not exercised.", Evidence: coverageEvidence(lines), Recommendation: "Prioritize tests for the coverage hotspots with the most uncovered lines, then enforce a non-decreasing CI gate."}, true
}

func branchCoverageFinding(branches model.Metric) (model.QualityFinding, bool) {
	switch {
	case branches.Total == 0:
		return model.QualityFinding{ID: "COV-003", Severity: severityInfo, Category: categoryCoverage, Title: "Branch coverage is unavailable", Detail: "Line coverage cannot show whether both outcomes of decisions were exercised.", Evidence: "coverage.summary.branches.total = 0", Recommendation: "Enable branch coverage where the ecosystem supports it and add decision-path tests for critical logic."}, true
	case branches.Pct < branchCoverageTarget:
		return model.QualityFinding{ID: "COV-004", Severity: severityMedium, Category: categoryCoverage, Title: "Low branch coverage", Detail: "Conditional behavior has less exercise than the recommended diagnostic baseline.", Evidence: coverageEvidence(branches), Recommendation: "Add boundary, negative, and alternate-path tests around uncovered decisions."}, true
	}
	return model.QualityFinding{}, false
}

// coverageEvidence renders a metric as "pct% (covered/total)".
func coverageEvidence(m model.Metric) string {
	return fmt.Sprintf("%.1f%% (%d/%d)", m.Pct, m.Covered, m.Total)
}

// hotspotFindings reports concentrated coverage risk and slow-test outliers.
func hotspotFindings(r *model.Report, q model.QualityReport) []model.QualityFinding {
	var out []model.QualityFinding
	highRisk := 0
	for _, h := range q.CoverageHotspots {
		if h.Risk == severityHigh {
			highRisk++
		}
	}
	if highRisk > 0 {
		out = append(out, model.QualityFinding{ID: "COV-005", Severity: severityHigh, Category: categoryRisk, Title: "Coverage risk is concentrated", Detail: "Low-covered files with many uncovered lines create disproportionate regression risk.", Evidence: fmt.Sprintf("%d high-risk file(s)", highRisk), Recommendation: "Start with the first high-risk files in the coverage risk map; test public behavior and failure paths before small utilities."})
	}
	if slowCount, threshold := slowOutliers(r); slowCount > 0 {
		out = append(out, model.QualityFinding{ID: "PERF-001", Severity: severityMedium, Category: categoryPerformance, Title: "Slow-test outliers", Detail: "A small set of tests is materially slower than the run's typical test and can lengthen feedback loops.", Evidence: fmt.Sprintf("%d test(s) slower than %.0f ms", slowCount, threshold), Recommendation: "Inspect setup and I/O in the ranked slow tests; keep integration behavior explicit rather than silently slowing unit suites."})
	}
	return out
}
