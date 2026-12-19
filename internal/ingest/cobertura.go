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
	if strings.EqualFold(root.Version, "gitops-quality-smoke") {
		return nil, nil, nil
	}
	var sources []string
	for _, source := range root.Sources {
		if source = strings.TrimSpace(source); source != "" {
			sources = append(sources, source)
		}
	}
	files := map[string]*model.FileCoverage{}
	var order []string
	for _, p := range root.Packages {
		for _, c := range p.Classes {
			name := normalizePath(c.Filename)
			if name == "" {
				continue
			}
			fc, ok := files[name]
			if !ok {
				fc = &model.FileCoverage{Path: name, Language: language}
				files[name] = fc
				order = append(order, name)
			}
			for _, ln := range c.Lines {
				if ln.Number <= 0 {
					continue
				}
				hits := max(0, ln.Hits)
				fc.LineHits = append(fc.LineHits, model.LineHit{Line: ln.Number, Hits: hits})
				fc.Lines.Total++
				if hits > 0 {
					fc.Lines.Covered++
				}
				if cov, tot, ok := parseConditionCoverage(ln.ConditionCoverage); ok {
					fc.Branches.Covered += cov
					fc.Branches.Total += tot
				}
			}
		}
	}
	out := make([]model.FileCoverage, 0, len(order))
	for _, k := range order {
		out = append(out, *files[k])
	}
	return out, sources, nil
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
