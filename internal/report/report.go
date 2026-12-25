// Package report renders a normalized model.Report into the formats consumers
// need: machine-readable interchange (json, junit, cobertura), human summaries
// (stdout, markdown), and rich visualizations (html dashboard + code-cov style
// coverage heatmap). Every format is derived from the same Report so they never
// disagree.
package report

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Format identifiers accepted by --format.
const (
	// FormatStdout is the concise console summary (written to a writer, not a file).
	FormatStdout = "stdout"
	// FormatJSON is the normalized report document, report.json.
	FormatJSON = "json"
	// FormatJUnit is the aggregated JUnit XML, junit.xml.
	FormatJUnit = "junit"
	// FormatCobertura is the aggregated Cobertura coverage XML.
	FormatCobertura = "cobertura"
	// FormatMarkdown is the human-readable report.md.
	FormatMarkdown = "markdown"
	// FormatHTML is the dashboard site: overview, insights and coverage heatmaps.
	FormatHTML = "html"
)

// Conventional output filenames; CI jobs and agents locate artifacts by these.
const (
	fileNameJSON      = "report.json"
	fileNameJUnit     = "junit.xml"
	fileNameCobertura = "coverage.cobertura.xml"
	fileNameMarkdown  = "report.md"
	fileNameHTML      = "index.html"
)

// Permissions for generated report directories and files.
const (
	dirPerm  = 0o755
	filePerm = 0o644
)

// Lower bounds, in percent, of the coverage grade bands.
const (
	gradeHighMinPct   = 90
	gradeGoodMinPct   = 75
	gradeMediumMinPct = 50
)

// AllFormats lists every renderable format (stdout excluded; it is implicit).
var AllFormats = []string{FormatJSON, FormatJUnit, FormatCobertura, FormatMarkdown, FormatHTML}

// FileName is the conventional output filename for a file-based format.
func FileName(format string) string {
	switch format {
	case FormatJSON:
		return fileNameJSON
	case FormatJUnit:
		return fileNameJUnit
	case FormatCobertura:
		return fileNameCobertura
	case FormatMarkdown:
		return fileNameMarkdown
	case FormatHTML:
		return fileNameHTML
	default:
		return format
	}
}

// Write renders the report in the given format. For FormatStdout it writes a
// summary to the provided writer; for file formats it writes into outDir and
// returns the path(s) produced. root is the project root, needed by the HTML
// coverage heatmap to read source files.
func Write(r *model.Report, format, outDir, root string) ([]string, error) {
	if format == FormatHTML {
		return writeHTML(r, outDir, root)
	}
	writers := map[string]func(*model.Report, string) error{
		FormatJSON:      writeJSON,
		FormatJUnit:     writeJUnit,
		FormatCobertura: writeCobertura,
		FormatMarkdown:  writeMarkdown,
	}
	write, ok := writers[format]
	if !ok {
		return nil, fmt.Errorf("unknown format: %s", format)
	}
	p := filepath.Join(outDir, FileName(format))
	return []string{p}, write(r, p)
}

func ensureDir(p string) error { return os.MkdirAll(p, dirPerm) }

func writeFile(path, content string) error {
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), filePerm)
}

// --- small shared presentation helpers ---

// gradeClass maps a coverage percentage to a CSS class / qualitative band.
func gradeClass(pct float64) string {
	switch {
	case pct >= gradeHighMinPct:
		return "high"
	case pct >= gradeGoodMinPct:
		return "good"
	case pct >= gradeMediumMinPct:
		return "medium"
	default:
		return "low"
	}
}

func pct1(v float64) string { return fmt.Sprintf("%.1f%%", v) }

func relPath(root, path string) string {
	if root == "" {
		return path
	}
	if rel, ok := relWithinRoot(root, path); ok {
		return filepath.ToSlash(rel)
	}
	return path
}

// worstFiles returns up to n files with the lowest line coverage (that have at
// least one coverable line), sorted ascending by percentage.
func worstFiles(files []model.FileCoverage, n int) []model.FileCoverage {
	cp := make([]model.FileCoverage, 0, len(files))
	for _, f := range files {
		if f.Lines.Total > 0 {
			cp = append(cp, f)
		}
	}
	sort.SliceStable(cp, func(i, j int) bool { return cp[i].Lines.Pct < cp[j].Lines.Pct })
	return cp[:min(n, len(cp))]
}

// failedCases returns every non-passing case across all suites, for surfacing
// in summaries.
func failedCases(r *model.Report) []failedCase {
	var out []failedCase
	for _, s := range r.Test.Suites {
		for _, c := range s.Cases {
			if c.Status == model.StatusFailed || c.Status == model.StatusError {
				out = append(out, failedCase{Suite: s.Name, Language: s.Language, Case: c})
			}
		}
	}
	return out
}

type failedCase struct {
	Suite    string
	Language string
	Case     model.TestCase
}
