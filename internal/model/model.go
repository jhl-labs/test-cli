// Package model defines the normalized, language-agnostic schema for test and
// coverage results. Every supported language (python, typescript, go, rust,
// csharp, java) is ingested from its native tool output and projected onto
// these structures so that downstream reports are identical regardless of the
// source toolchain.
package model

import "time"

// SchemaID identifies the version of the normalized JSON schema. Consumers
// (AI agents, dashboards) should branch on this when the shape changes.
const SchemaID = "test-cli/report@2"

// Status values for an individual test case.
const (
	StatusPassed  = "passed"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
	StatusError   = "error"
)

// Report is the top-level normalized document emitted as report.json. It is the
// single source of truth that every other format (JUnit, Cobertura, Markdown,
// HTML) is rendered from.
type Report struct {
	Schema      string         `json:"schema"`
	ToolVersion string         `json:"toolVersion"`
	GeneratedAt time.Time      `json:"generatedAt"`
	Root        string         `json:"root"`
	Source      *Source        `json:"source,omitempty"`
	Languages   []string       `json:"languages"`
	Test        TestReport     `json:"test"`
	Coverage    CoverageReport `json:"coverage"`
	Quality     QualityReport  `json:"quality"`
	Risk        *RiskAnalysis  `json:"risk,omitempty"`
	Messages    []string       `json:"messages,omitempty"`
}

// Source binds the report to the source revision it was measured on, so a
// consumer combining several reports can refuse evidence from different
// commits. It is omitted entirely when the root is not inside a Git work tree
// (or git could not be run); it never carries an empty or guessed commit.
type Source struct {
	// Commit is the full lowercase 40-hex SHA of HEAD in the Git work tree that
	// contains the report root.
	Commit string `json:"commit"`
	// Dirty reports uncommitted changes in that work tree (tracked or
	// untracked, ignoring the tool's own output directory): the evidence then
	// describes "Commit plus local edits".
	Dirty bool `json:"dirty"`
}

// TestReport aggregates all test suites discovered across all languages.
type TestReport struct {
	Summary TestSummary `json:"summary"`
	Suites  []TestSuite `json:"suites"`
}

// TestSummary holds rolled-up counts. It is used both at the report level and
// per-suite.
type TestSummary struct {
	Total      int     `json:"total"`
	Passed     int     `json:"passed"`
	Failed     int     `json:"failed"`
	Skipped    int     `json:"skipped"`
	Errors     int     `json:"errors"`
	DurationMs float64 `json:"durationMs"`
}

// Passing reports whether the run is green (no failures or errors).
func (s TestSummary) Passing() bool { return s.Failed == 0 && s.Errors == 0 }

// PassRate returns the fraction of executed (non-skipped) tests that passed.
func (s TestSummary) PassRate() float64 {
	executed := s.Total - s.Skipped
	if executed <= 0 {
		return 1
	}
	return float64(s.Passed) / float64(executed)
}

// TestSuite is a group of test cases, typically one source file or test class.
type TestSuite struct {
	Name       string      `json:"name"`
	Language   string      `json:"language"`
	File       string      `json:"file,omitempty"`
	DurationMs float64     `json:"durationMs"`
	Summary    TestSummary `json:"summary"`
	Cases      []TestCase  `json:"cases"`
}

// TestCase is a single executed test.
type TestCase struct {
	Name       string  `json:"name"`
	Classname  string  `json:"classname,omitempty"`
	Status     string  `json:"status"`
	DurationMs float64 `json:"durationMs"`
	Message    string  `json:"message,omitempty"`
	Detail     string  `json:"detail,omitempty"`
}

// CoverageReport aggregates line and branch coverage across all files.
type CoverageReport struct {
	Summary CoverageSummary `json:"summary"`
	Files   []FileCoverage  `json:"files"`
}

// CoverageSummary holds rolled-up coverage metrics.
type CoverageSummary struct {
	Lines    Metric `json:"lines"`
	Branches Metric `json:"branches"`
}

// Metric is a covered/total pair with a derived percentage.
type Metric struct {
	Covered int     `json:"covered"`
	Total   int     `json:"total"`
	Pct     float64 `json:"pct"`
}

// Recompute refreshes Pct from Covered/Total.
func (m *Metric) Recompute() {
	if m.Total < 0 {
		m.Total = 0
	}
	if m.Covered < 0 {
		m.Covered = 0
	}
	if m.Covered > m.Total {
		m.Covered = m.Total
	}
	if m.Total <= 0 {
		m.Pct = 0
		return
	}
	m.Pct = float64(m.Covered) / float64(m.Total) * 100
}

// add accumulates another metric's counts; call Recompute afterwards.
func (m *Metric) add(other Metric) {
	m.Covered += other.Covered
	m.Total += other.Total
}

// FileCoverage holds per-file coverage including per-line hit counts used to
// render the code-cov style heatmap.
type FileCoverage struct {
	Path string `json:"path"`
	// RelPath is the slash-separated path of the same file relative to the
	// report root, set only when Path could be mapped to an existing file
	// beneath it. Path keeps the coverage tool's own spelling (a module import
	// path for Go); RelPath is the spelling to join with repository paths.
	RelPath  string    `json:"relPath,omitempty"`
	Language string    `json:"language,omitempty"`
	Lines    Metric    `json:"lines"`
	Branches Metric    `json:"branches"`
	LineHits []LineHit `json:"lineHits,omitempty"`
}

// LineHit records the execution count for a single source line. Hits < 0 means
// the line is not instrumented (not coverable) and is rendered neutral.
type LineHit struct {
	Line int `json:"line"`
	Hits int `json:"hits"`
}
