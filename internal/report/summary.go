package report

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// This file holds the run-level facts every summary format (stdout, Markdown,
// HTML dashboard) derives its wording from, so the formats cannot disagree.

// runOutcome classifies a run for the status banners of every summary format.
type runOutcome int

const (
	outcomePass runOutcome = iota
	outcomeFail
	outcomeNoTests
)

// outcomeOf reports whether the run executed nothing, failed, or passed. A run
// whose tests were all skipped counts as having no executable tests.
func outcomeOf(ts model.TestSummary) runOutcome {
	switch {
	case ts.Total-ts.Skipped <= 0:
		return outcomeNoTests
	case ts.Passing():
		return outcomePass
	default:
		return outcomeFail
	}
}

// label picks the wording a renderer uses for this outcome.
func (o runOutcome) label(pass, fail, noTests string) string {
	switch o {
	case outcomeNoTests:
		return noTests
	case outcomeFail:
		return fail
	default:
		return pass
	}
}

type langStats struct {
	tests  model.TestSummary
	covCov int
	covTot int
}

func (s langStats) linePct() float64 {
	if s.covTot == 0 {
		return 0
	}
	return float64(s.covCov) / float64(s.covTot) * 100
}

func groupByLanguage(r *model.Report) map[string]*langStats {
	m := map[string]*langStats{}
	get := func(l string) *langStats {
		if l == "" {
			l = "unknown"
		}
		s, ok := m[l]
		if !ok {
			s = &langStats{}
			m[l] = s
		}
		return s
	}
	for _, suite := range r.Test.Suites {
		s := get(suite.Language)
		s.tests.Total += suite.Summary.Total
		s.tests.Passed += suite.Summary.Passed
		s.tests.Failed += suite.Summary.Failed
		s.tests.Errors += suite.Summary.Errors
		s.tests.Skipped += suite.Summary.Skipped
	}
	for _, f := range r.Coverage.Files {
		s := get(f.Language)
		s.covCov += f.Lines.Covered
		s.covTot += f.Lines.Total
	}
	return m
}

// sortedKeys returns the language names in stable alphabetical order.
func sortedKeys(m map[string]*langStats) []string {
	return slices.Sorted(maps.Keys(m))
}

// writeProvenance writes the optional source-revision and language lines of a
// summary header, each in the caller's format and only when known.
func writeProvenance(w io.Writer, r *model.Report, sourceFormat, languagesFormat string) {
	if label := SourceLabel(r.Source); label != "" {
		fmt.Fprintf(w, sourceFormat, label)
	}
	if len(r.Languages) > 0 {
		fmt.Fprintf(w, languagesFormat, strings.Join(r.Languages, ", "))
	}
}

// SourceLabel renders report provenance for people: the short commit, plus a
// "dirty" marker when the work tree had uncommitted changes. It is empty when
// the report carries no source (not a Git work tree, or an older report).
func SourceLabel(source *model.Source) string {
	if source == nil || source.Commit == "" {
		return ""
	}
	label := source.Commit
	if len(label) > 12 {
		label = label[:12]
	}
	if source.Dirty {
		label += " (dirty)"
	}
	return label
}
