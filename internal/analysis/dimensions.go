package analysis

import (
	"fmt"
	"math"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Weights of the quality dimensions; they sum to 100.
const weightReliability = 35
const weightLineCoverage = 30
const weightBranches = 10
const weightHygiene = 15
const weightDistribution = 10

// Reliability is capped while any test fails or errors, however high the pass
// rate of a large suite is.
const reliabilityCapWithFailures = 60
const reliabilityCapWithErrors = 35

// smellPenalty is the hygiene deduction for one static smell rule: perHit
// points per occurrence, at most limit in total.
type smellPenalty struct {
	rule          string
	perHit, limit int
}

func smellPenalties() []smellPenalty {
	return []smellPenalty{
		{ruleFocusedTest, 30, 60},
		{ruleDisabledTest, 3, 25},
		{ruleHardWait, 5, 25},
		{ruleLargeTestFile, 5, 15},
	}
}

func dimensions(r *model.Report, q model.QualityReport) []model.QualityDimension {
	ts, cov := r.Test.Summary, r.Coverage.Summary
	distribution, coveredFiles := coverageDistribution(r.Coverage.Files)
	branchDetail := "No branch coverage data was reported"
	if cov.Branches.Total > 0 {
		branchDetail = fmt.Sprintf("%d/%d branches covered", cov.Branches.Covered, cov.Branches.Total)
	}
	return []model.QualityDimension{
		{ID: "reliability", Name: "Test reliability", Score: reliabilityScore(ts), Weight: weightReliability, Detail: fmt.Sprintf("%d passed, %d failed, %d errors", ts.Passed, ts.Failed, ts.Errors)},
		{ID: "line-coverage", Name: "Line coverage", Score: rounded(cov.Lines.Pct), Weight: weightLineCoverage, Detail: fmt.Sprintf("%d/%d executable lines covered", cov.Lines.Covered, cov.Lines.Total)},
		{ID: "branch-coverage", Name: "Branch coverage", Score: rounded(cov.Branches.Pct), Weight: weightBranches, Detail: branchDetail},
		{ID: "test-hygiene", Name: "Test hygiene", Score: hygieneScore(ts, q.Static.Smells), Weight: weightHygiene, Detail: fmt.Sprintf("%d skipped tests, %d static test smells", ts.Skipped, len(q.Static.Smells))},
		{ID: "coverage-distribution", Name: "Coverage distribution", Score: distribution, Weight: weightDistribution, Detail: fmt.Sprintf("Equal-weight average across %d covered files", coveredFiles)},
	}
}

func reliabilityScore(ts model.TestSummary) int {
	if ts.Total-ts.Skipped <= 0 {
		return 0
	}
	score := rounded(ts.PassRate() * 100)
	if ts.Failed > 0 {
		score = min(score, reliabilityCapWithFailures)
	}
	if ts.Errors > 0 {
		score = min(score, reliabilityCapWithErrors)
	}
	return score
}

func hygieneScore(ts model.TestSummary, smells []model.StaticSmell) int {
	hygiene := 100
	if ts.Total > 0 {
		hygiene -= rounded(float64(ts.Skipped) / float64(ts.Total) * 100)
	}
	counts := smellCounts(smells)
	for _, penalty := range smellPenalties() {
		hygiene -= min(counts[penalty.rule]*penalty.perHit, penalty.limit)
	}
	return clamp(hygiene)
}

// coverageDistribution averages per-file line coverage with equal weight per
// file, so one large well-covered file cannot hide many uncovered small ones.
func coverageDistribution(files []model.FileCoverage) (score, coveredFiles int) {
	for _, f := range files {
		if f.Lines.Total == 0 {
			continue
		}
		score += rounded(f.Lines.Pct)
		coveredFiles++
	}
	if coveredFiles > 0 {
		score = clamp(rounded(float64(score) / float64(coveredFiles)))
	}
	return score, coveredFiles
}

func smellCounts(smells []model.StaticSmell) map[string]int {
	counts := map[string]int{}
	for _, smell := range smells {
		counts[smell.Rule]++
	}
	return counts
}

func weightedScore(dims []model.QualityDimension) int {
	total, weights := 0, 0
	for _, d := range dims {
		total += clamp(d.Score) * d.Weight
		weights += d.Weight
	}
	if weights == 0 {
		return 0
	}
	return clamp(rounded(float64(total) / float64(weights)))
}

func grade(score int) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 60:
		return "D"
	default:
		return "F"
	}
}

func rounded(v float64) int { return int(math.Round(v)) }
func clamp(v int) int       { return max(0, min(100, v)) }
