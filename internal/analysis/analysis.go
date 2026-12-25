// Package analysis derives a standardized QA assessment from normalized test
// and coverage data and performs a lightweight, cross-language scan of test
// source files. The rules are deliberately conservative and evidence based;
// for example, a single run can rank slow tests but cannot claim flakiness.
package analysis

import (
	"sort"

	"github.com/jhl-labs/test-cli/internal/model"
)

// ID prefixes of findings owned by the derived analyses (baseline comparison,
// history, and change coverage). Evaluate carries them over unchanged.
const prefixRegression = "REG-"
const prefixFlaky = "FLAKY-"
const prefixTrend = "TREND-"
const prefixChange = "CHG-"

// Evaluate refreshes the report's quality assessment. Call it after Normalize
// so every score is derived from finalized test and coverage rollups.
func Evaluate(r *model.Report, root string) {
	previous := r.Quality
	q := model.QualityReport{Static: previous.Static, Comparison: previous.Comparison, History: previous.History, Changes: previous.Changes}
	var sourceStats []sourceFileStat
	if scanned, stats, index, ok := scanProjectIndex(root); ok {
		q.Static = scanned
		sourceStats = stats
		// Only a readable root can confirm (or refute) a mapping; without
		// one, relPath values already in a re-rendered report are kept.
		assignRelPaths(r.Coverage.Files, index)
	}
	if len(r.Languages) == 0 {
		r.Languages = append(r.Languages, inventoryLanguages(q.Static.Inventory)...)
	}
	q.SlowTests = slowTests(r)
	q.CoverageHotspots = coverageHotspots(r)
	r.Risk = analyzeRisk(r, root, sourceStats)
	q.Findings = append(findings(r, q), riskFindings(r)...)
	q.Findings = append(q.Findings, findingsWithPrefix(previous.Findings, prefixRegression, prefixFlaky, prefixTrend, prefixChange)...)
	sortFindings(q.Findings)
	q.Dimensions = dimensions(r, q)
	q.Score = weightedScore(q.Dimensions)
	q.Grade = grade(q.Score)
	q.Risk = risk(q.Score, q.Findings)
	q.Summary = summarize(q.Findings)
	r.Quality = q
}

// inventoryLanguages lists, sorted, the languages that have at least one
// scanned source or test file.
func inventoryLanguages(inventory []model.LanguageInventory) []string {
	var languages []string
	for _, entry := range inventory {
		if entry.SourceFiles+entry.TestFiles > 0 {
			languages = append(languages, entry.Language)
		}
	}
	sort.Strings(languages)
	return languages
}
