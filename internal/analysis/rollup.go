package analysis

import (
	"sort"

	"github.com/jhl-labs/test-cli/internal/model"
)

// sortFindings orders findings by severity, then ID, keeping the relative
// order of equal entries.
func sortFindings(findings []model.QualityFinding) {
	sort.SliceStable(findings, func(i, j int) bool {
		a, b := severityRank(findings[i].Severity), severityRank(findings[j].Severity)
		if a != b {
			return a < b
		}
		return findings[i].ID < findings[j].ID
	})
}

// findingsWithPrefix returns the findings whose ID starts with any prefix.
func findingsWithPrefix(findings []model.QualityFinding, prefixes ...string) []model.QualityFinding {
	var out []model.QualityFinding
	for _, finding := range findings {
		if hasAnyPrefix(finding.ID, prefixes...) {
			out = append(out, finding)
		}
	}
	return out
}

// replaceDerivedFindings swaps the findings of one derived analysis (ID
// prefixes) for a fresh set and refreshes the rollups that depend on them.
func replaceDerivedFindings(q *model.QualityReport, fresh []model.QualityFinding, prefixes ...string) {
	kept := make([]model.QualityFinding, 0, len(q.Findings))
	for _, finding := range q.Findings {
		if !hasAnyPrefix(finding.ID, prefixes...) {
			kept = append(kept, finding)
		}
	}
	q.Findings = append(kept, fresh...)
	sortFindings(q.Findings)
	q.Summary = summarize(q.Findings)
	q.Risk = risk(q.Score, q.Findings)
}

func risk(score int, findings []model.QualityFinding) string {
	hasHigh := false
	for _, f := range findings {
		if f.Severity == severityCritical {
			return severityCritical
		}
		if f.Severity == severityHigh {
			hasHigh = true
		}
	}
	if score < 60 || hasHigh {
		return severityHigh
	}
	if score < 80 {
		return "moderate"
	}
	return severityLow
}

func summarize(findings []model.QualityFinding) model.FindingSummary {
	var s model.FindingSummary
	for _, f := range findings {
		switch f.Severity {
		case severityCritical:
			s.Critical++
		case severityHigh:
			s.High++
		case severityMedium:
			s.Medium++
		case severityLow:
			s.Low++
		case severityInfo:
			s.Info++
		}
	}
	return s
}

func severityRank(severity string) int {
	switch severity {
	case severityCritical:
		return 0
	case severityHigh:
		return 1
	case severityMedium:
		return 2
	case severityLow:
		return 3
	default:
		return 4
	}
}
