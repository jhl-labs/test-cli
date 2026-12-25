package ingest

import (
	"encoding/xml"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Cobertura is the most widely shared coverage interchange format: emitted by
// coverage.py (--cov-report=xml), jest/nyc (cobertura reporter), coverlet
// (.NET), and cargo-llvm-cov (--cobertura).
type coberturaRoot struct {
	XMLName  xml.Name           `xml:"coverage"`
	Version  string             `xml:"version,attr"`
	Sources  []string           `xml:"sources>source"`
	Packages []coberturaPackage `xml:"packages>package"`
}

type coberturaPackage struct {
	Classes []coberturaClass `xml:"classes>class"`
}

type coberturaClass struct {
	Filename string          `xml:"filename,attr"`
	Lines    []coberturaLine `xml:"lines>line"`
}

type coberturaLine struct {
	Number int  `xml:"number,attr"`
	Hits   int  `xml:"hits,attr"`
	Branch bool `xml:"branch,attr"`
	// condition-coverage like "50% (1/2)"
	ConditionCoverage string `xml:"condition-coverage,attr"`
}

// smokeCoberturaVersion marks the placeholder document written by the GitOps
// quality smoke test; it carries no real coverage and is ignored.
const smokeCoberturaVersion = "gitops-quality-smoke"

func looksLikeCobertura(data []byte) bool {
	head := sniffHead(data)
	return strings.Contains(head, "<coverage") && strings.Contains(head, "<packages")
}

// ParseCobertura parses a Cobertura XML document into per-file coverage.
func ParseCobertura(data []byte, language string) ([]model.FileCoverage, error) {
	files, _, err := parseCobertura(data, language)
	return files, err
}

// parseCobertura additionally returns the document's <sources> roots. Tools
// such as coverage.py emit class filenames relative to one of those roots
// rather than to the repository, so callers that know the project root can use
// them to recover repository-relative paths.
func parseCobertura(data []byte, language string) ([]model.FileCoverage, []string, error) {
	var root coberturaRoot
	if err := xml.Unmarshal(data, &root); err != nil {
		return nil, nil, err
	}
	if strings.EqualFold(root.Version, smokeCoberturaVersion) {
		return nil, nil, nil
	}
	files := coverageFileSet{language: language, byPath: map[string]*model.FileCoverage{}}
	for _, p := range root.Packages {
		for _, c := range p.Classes {
			if name := normalizePath(c.Filename); name != "" {
				addCoberturaLines(files.file(name), c.Lines)
			}
		}
	}
	return files.list(), nonBlankSources(root.Sources), nil
}

// nonBlankSources trims the <source> roots and drops empty ones.
func nonBlankSources(raw []string) []string {
	var sources []string
	for _, source := range raw {
		if source = strings.TrimSpace(source); source != "" {
			sources = append(sources, source)
		}
	}
	return sources
}

func addCoberturaLines(fc *model.FileCoverage, lines []coberturaLine) {
	for _, ln := range lines {
		if ln.Number <= 0 {
			continue
		}
		addLineHit(fc, ln.Number, max(0, ln.Hits))
		if covered, total, ok := parseConditionCoverage(ln.ConditionCoverage); ok {
			fc.Branches.Covered += covered
			fc.Branches.Total += total
		}
	}
}

// coverageFileSet merges classes that name the same file (partial classes,
// equivalent spellings) into one entry, preserving first-seen order.
type coverageFileSet struct {
	language string
	byPath   map[string]*model.FileCoverage
	order    []string
}

func (s *coverageFileSet) file(path string) *model.FileCoverage {
	fc, ok := s.byPath[path]
	if !ok {
		fc = &model.FileCoverage{Path: path, Language: s.language}
		s.byPath[path] = fc
		s.order = append(s.order, path)
	}
	return fc
}

func (s *coverageFileSet) list() []model.FileCoverage {
	out := make([]model.FileCoverage, 0, len(s.order))
	for _, path := range s.order {
		out = append(out, *s.byPath[path])
	}
	return out
}

// parseConditionCoverage extracts "(covered/total)" from strings like
// "50% (1/2)".
func parseConditionCoverage(s string) (covered, total int, ok bool) {
	open := strings.IndexByte(s, '(')
	close := strings.IndexByte(s, ')')
	if open < 0 || close < open {
		return 0, 0, false
	}
	frac := s[open+1 : close]
	before, after, ok := strings.Cut(frac, "/")
	if !ok {
		return 0, 0, false
	}
	covered, coveredOK := parseNonNegativeInt(before)
	total, totalOK := parseNonNegativeInt(after)
	return covered, total, coveredOK && totalOK && total > 0 && covered <= total
}
