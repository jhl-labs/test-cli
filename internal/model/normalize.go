package model

import (
	"math"
	"sort"
	"strings"
)

// Normalize recomputes every derived field (summaries, percentages) bottom-up
// so callers can build a Report by appending raw suites/files and finalize in
// one pass. It also sorts suites and files deterministically for stable output.
func (r *Report) Normalize() {
	if r.Schema == "" {
		r.Schema = SchemaID
	}
	r.Test.rollUp()
	r.Coverage.rollUp()
	sort.SliceStable(r.Test.Suites, func(i, j int) bool {
		a, b := r.Test.Suites[i], r.Test.Suites[j]
		if a.Language != b.Language {
			return a.Language < b.Language
		}
		return a.Name < b.Name
	})
	sort.SliceStable(r.Coverage.Files, func(i, j int) bool {
		return r.Coverage.Files[i].Path < r.Coverage.Files[j].Path
	})
	r.Languages = uniqueSortedLanguages(r.Languages)
}

// rollUp repairs every suite and recomputes the report-level test summary.
func (t *TestReport) rollUp() {
	var total TestSummary
	for i := range t.Suites {
		suite := &t.Suites[i]
		suite.rollUp()
		total.Total += suite.Summary.Total
		total.Passed += suite.Summary.Passed
		total.Failed += suite.Summary.Failed
		total.Skipped += suite.Summary.Skipped
		total.Errors += suite.Summary.Errors
		total.DurationMs += suite.DurationMs
	}
	t.Summary = total
}

// rollUp repairs the suite's cases and recomputes its summary. A suite without
// a usable duration of its own takes the sum of its cases.
func (s *TestSuite) rollUp() {
	var summary TestSummary
	for i := range s.Cases {
		s.Cases[i].repair()
		summary.count(s.Cases[i])
	}
	s.DurationMs = sanitizeDuration(s.DurationMs)
	if s.DurationMs == 0 {
		s.DurationMs = summary.DurationMs
	}
	s.Summary = summary
}

// repair zeroes an impossible duration and turns a missing or unknown status
// into an error so that unverifiable evidence can never be counted as passing.
func (c *TestCase) repair() {
	c.DurationMs = sanitizeDuration(c.DurationMs)
	switch c.Status {
	case StatusPassed, StatusFailed, StatusSkipped, StatusError:
		return
	}
	invalid := c.Status
	c.Status = StatusError
	switch {
	case c.Message != "":
	case invalid == "":
		c.Message = "test status was not reported"
	default:
		c.Message = "unknown test status: " + invalid
	}
}

// count adds one case, whose status must already be repaired, to the summary.
func (s *TestSummary) count(c TestCase) {
	s.Total++
	s.DurationMs += c.DurationMs
	switch c.Status {
	case StatusPassed:
		s.Passed++
	case StatusFailed:
		s.Failed++
	case StatusSkipped:
		s.Skipped++
	default:
		s.Errors++
	}
}

// sanitizeDuration replaces durations no clock can produce with zero.
func sanitizeDuration(ms float64) float64 {
	if ms < 0 || math.IsNaN(ms) || math.IsInf(ms, 0) {
		return 0
	}
	return ms
}

// rollUp merges duplicate files and recomputes every coverage percentage.
func (c *CoverageReport) rollUp() {
	c.Files = mergeCoverageFiles(c.Files)
	var summary CoverageSummary
	for i := range c.Files {
		f := &c.Files[i]
		f.Lines.Recompute()
		f.Branches.Recompute()
		summary.Lines.add(f.Lines)
		summary.Branches.add(f.Branches)
	}
	summary.Lines.Recompute()
	summary.Branches.Recompute()
	c.Summary = summary
}

// uniqueSortedLanguages trims, de-duplicates and sorts the language labels in
// place, dropping blanks.
func uniqueSortedLanguages(languages []string) []string {
	seen := make(map[string]bool, len(languages))
	unique := languages[:0]
	for _, language := range languages {
		language = strings.TrimSpace(language)
		if language == "" || seen[language] {
			continue
		}
		seen[language] = true
		unique = append(unique, language)
	}
	sort.Strings(unique)
	return unique
}

// mergeCoverageFiles prevents overlapping artifacts (for example multiple
// .NET test projects or both Cobertura and LCOV) from double-counting the same
// executable lines. Per-line hits are unioned using the maximum observed hit
// count. Branch formats do not expose stable branch identities, so the most
// complete branch metric is retained conservatively instead of summed.
func mergeCoverageFiles(files []FileCoverage) []FileCoverage {
	byPath := map[string]*coverageAccumulator{}
	var order []string
	for _, incoming := range files {
		path := NormalizeCoveragePath(incoming.Path)
		a := byPath[path]
		if a == nil {
			a = &coverageAccumulator{file: FileCoverage{Path: path, Language: incoming.Language}, hits: map[int]int{}}
			byPath[path] = a
			order = append(order, path)
		}
		a.merge(incoming)
	}
	out := make([]FileCoverage, 0, len(order))
	for _, path := range order {
		out = append(out, byPath[path].result())
	}
	return out
}

// uninstrumentedHits is the LineHit.Hits value of a line that is not coverable.
const uninstrumentedHits = -1

// coverageAccumulator merges every report of one file.
type coverageAccumulator struct {
	file FileCoverage
	hits map[int]int // line -> highest observed hit count
}

func (a *coverageAccumulator) merge(incoming FileCoverage) {
	if a.file.Language == "" {
		a.file.Language = incoming.Language
	}
	if a.file.RelPath == "" {
		a.file.RelPath = incoming.RelPath
	}
	if betterMetric(incoming.Lines, a.file.Lines) {
		a.file.Lines = incoming.Lines
	}
	if betterMetric(incoming.Branches, a.file.Branches) {
		a.file.Branches = incoming.Branches
	}
	for _, hit := range incoming.LineHits {
		if hit.Line <= 0 {
			continue
		}
		hits := max(hit.Hits, uninstrumentedHits)
		if previous, ok := a.hits[hit.Line]; !ok || hits > previous {
			a.hits[hit.Line] = hits
		}
	}
}

// result returns the merged file. When per-line evidence exists the line
// metric is recounted from it; otherwise the best reported metric stands.
func (a *coverageAccumulator) result() FileCoverage {
	if len(a.hits) == 0 {
		return a.file
	}
	lines := make([]int, 0, len(a.hits))
	for line := range a.hits {
		lines = append(lines, line)
	}
	sort.Ints(lines)
	file := a.file
	file.LineHits = make([]LineHit, 0, len(lines))
	file.Lines = Metric{}
	for _, line := range lines {
		hits := a.hits[line]
		file.LineHits = append(file.LineHits, LineHit{Line: line, Hits: hits})
		if hits < 0 {
			continue
		}
		file.Lines.Total++
		if hits > 0 {
			file.Lines.Covered++
		}
	}
	return file
}

// NormalizeCoveragePath canonicalizes a file path to forward slashes and trims
// surrounding space and leading "./" segments, so that paths reported by
// different coverage tools for the same file compare equal.
func NormalizeCoveragePath(value string) string {
	value = strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")
	for strings.HasPrefix(value, "./") {
		value = strings.TrimPrefix(value, "./")
	}
	return value
}

func betterMetric(candidate, current Metric) bool {
	return candidate.Total > current.Total || (candidate.Total == current.Total && candidate.Covered > current.Covered)
}
