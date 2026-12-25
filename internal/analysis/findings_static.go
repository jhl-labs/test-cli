package analysis

import (
	"fmt"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Test-design thresholds.
const densityMinSourceLines = 200
const densityMinRatio = 0.15
const riskHotspotScore = 0.6
const smokeOnlyShare = 0.3
const assertDensityMinFuncs = 10
const assertDensityPerFunc = 1.0

func testDesignFindings(r *model.Report, static model.StaticAnalysis) []model.QualityFinding {
	var out []model.QualityFinding
	if static.SourceFiles > 0 && static.TestFiles == 0 && r.Test.Summary.Total == 0 {
		out = append(out, model.QualityFinding{ID: "STATIC-001", Severity: severityHigh, Category: categoryTestDesign, Title: "No test source files found", Detail: "Production source was detected without conventional test files or executable test results.", Evidence: fmt.Sprintf("%d source files", static.SourceFiles), Recommendation: "Add tests using the ecosystem's conventional naming so local tools and CI can discover them consistently."})
	}
	if static.SourceLines >= densityMinSourceLines && static.TestToSourceRatio < densityMinRatio {
		out = append(out, model.QualityFinding{ID: "STATIC-002", Severity: severityMedium, Category: categoryTestDesign, Title: "Low test-code density", Detail: "The amount of test code is small relative to production code; this is a prioritization signal, not a coverage substitute.", Evidence: fmt.Sprintf("%.2f test/source LOC ratio", static.TestToSourceRatio), Recommendation: "Review the coverage risk map and add focused tests around high-change or high-impact behavior."})
	}
	if static.UnmappedSources > 0 {
		severity := severityIf(unmappedTopRisk(r.Risk, static.TestMappings), severityHigh, severityMedium)
		out = append(out, model.QualityFinding{ID: "STATIC-007", Severity: severity, Category: categoryTestDesign, Title: "Source files without mapped tests", Detail: "Heuristic name/import mapping found production source files that no test file appears to exercise.", Evidence: fmt.Sprintf("%d unmapped source file(s); see quality.static.testMappings", static.UnmappedSources), Recommendation: "Add conventionally named tests for the unmapped files, starting with any that also appear in report.risk."})
	}
	return out
}

// unmappedTopRisk reports whether any source file without a mapped test is
// also one of the top risk hotspots.
func unmappedTopRisk(risk *model.RiskAnalysis, mappings []model.TestMapping) bool {
	if risk == nil {
		return false
	}
	topRisk := map[string]bool{}
	for _, f := range risk.Files {
		if f.RiskScore >= riskHotspotScore {
			topRisk[f.Path] = true
		}
	}
	for _, m := range mappings {
		if len(m.TestPaths) == 0 && topRisk[m.SourcePath] {
			return true
		}
	}
	return false
}

// assertionFindings reports tests that execute code without verifying it.
func assertionFindings(mappings []model.TestMapping) []model.QualityFinding {
	totalAsserts, totalFuncs, smokeFiles, filesWithTests := 0, 0, 0, 0
	for _, m := range mappings {
		if len(m.TestPaths) == 0 {
			continue
		}
		filesWithTests++
		totalAsserts += m.AssertionCount
		totalFuncs += m.TestFuncCount
		if m.TestFuncCount > 0 && m.AssertionCount == 0 {
			smokeFiles++
		}
	}
	var out []model.QualityFinding
	if filesWithTests > 0 && float64(smokeFiles)/float64(filesWithTests) >= smokeOnlyShare {
		out = append(out, model.QualityFinding{ID: "STATIC-008", Severity: severityMedium, Category: categoryTestDesign, Title: "Smoke-only tests without assertions", Detail: "A large share of mapped test files execute code without asserting on behavior, so coverage overstates verification.", Evidence: fmt.Sprintf("%d of %d mapped source file(s) have tests with zero assertions", smokeFiles, filesWithTests), Recommendation: "Add assertions on observable behavior to the zero-assertion tests; execution without verification catches only crashes."})
	}
	if totalFuncs >= assertDensityMinFuncs && float64(totalAsserts)/float64(totalFuncs) < assertDensityPerFunc {
		out = append(out, model.QualityFinding{ID: "STATIC-009", Severity: severityLow, Category: categoryTestDesign, Title: "Low assertion density", Detail: "Tests average fewer than one detected assertion each; weak assertions limit mutation resistance.", Evidence: fmt.Sprintf("%d assertion(s) across %d test function(s)", totalAsserts, totalFuncs), Recommendation: "Strengthen tests around core behavior with explicit expected-value assertions."})
	}
	return out
}

func smellFindings(smells []model.StaticSmell) []model.QualityFinding {
	type smellMeta struct{ id, severity, title, recommendation string }
	meta := map[string]smellMeta{
		ruleFocusedTest:   {"STATIC-003", severityHigh, "Focused tests are committed", "Remove .only/fdescribe/fit markers so the full suite cannot be accidentally narrowed."},
		ruleDisabledTest:  {"STATIC-004", severityMedium, "Disabled tests are present", "Give every disabled test a reason and expiry, or restore/remove it."},
		ruleHardWait:      {"STATIC-005", severityMedium, "Hard waits in tests", "Replace fixed sleeps/delays with deterministic clocks, events, polling, or explicit synchronization."},
		ruleLargeTestFile: {"STATIC-006", severityLow, "Very large test files", "Split large test files by behavior or fixture scope to improve ownership and diagnosis."},
	}
	var out []model.QualityFinding
	for rule, count := range smellCounts(smells) {
		m, ok := meta[rule]
		if !ok {
			continue
		}
		out = append(out, model.QualityFinding{ID: m.id, Severity: m.severity, Category: categoryStaticAnalysis, Title: m.title, Detail: "Portable source heuristics found a test-maintainability risk.", Evidence: fmt.Sprintf("%d occurrence(s); see quality.static.smells", count), Recommendation: m.recommendation})
	}
	return out
}
