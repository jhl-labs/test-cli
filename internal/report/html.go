package report

import (
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

//go:embed templates/*.tmpl
var templatesFS embed.FS

var tmpl = template.Must(template.New("").Funcs(template.FuncMap{
	"pct1": pct1,
	"add":  func(a, b int) int { return a + b },
}).ParseFS(templatesFS, "templates/*.tmpl"))

// timestampLayout is the human-readable UTC timestamp used across the HTML
// pages and the Markdown report.
const timestampLayout = "2006-01-02 15:04:05 UTC"

// pageMeta is the provenance footer shared by every HTML page view model.
type pageMeta struct {
	Schema      string
	ToolVersion string
	GeneratedAt string
}

func newPageMeta(r *model.Report) pageMeta {
	return pageMeta{
		Schema:      r.Schema,
		ToolVersion: r.ToolVersion,
		GeneratedAt: r.GeneratedAt.UTC().Format(timestampLayout),
	}
}

// htmlSite accumulates the pages rendered for one report.
type htmlSite struct {
	written []string
}

// page renders one template to path and records the file as written.
func (s *htmlSite) page(templateName, path string, data any) error {
	if err := renderTemplate(templateName, path, data); err != nil {
		return err
	}
	s.written = append(s.written, path)
	return nil
}

// writeHTML renders the full HTML site: overview and QA insights pages plus
// coverage maps and code-cov style source heatmaps. Returns every file written.
func writeHTML(r *model.Report, outDir, root string) ([]string, error) {
	if err := ensureDir(outDir); err != nil {
		return nil, err
	}
	// Coverage pages are a generated subtree. Remove pages from earlier runs so
	// deleted files or a coverage-free re-render cannot leave stale source code
	// accessible in the report artifact.
	covDir := filepath.Join(outDir, "coverage")
	if err := os.RemoveAll(covDir); err != nil {
		return nil, err
	}
	site := &htmlSite{}
	if err := site.page("dashboard.html.tmpl", filepath.Join(outDir, fileNameHTML), buildDashboard(r)); err != nil {
		return nil, err
	}
	// Cross-cutting QA diagnostics and test-performance insights.
	if err := site.page("insights.html.tmpl", filepath.Join(outDir, "insights.html"), buildInsights(r)); err != nil {
		return nil, err
	}
	if err := site.coveragePages(r, covDir, root); err != nil {
		return nil, err
	}
	return site.written, nil
}

// coveragePages renders the coverage heatmap site: an index plus one page per
// covered file. Nothing is written when the report has no coverage.
func (s *htmlSite) coveragePages(r *model.Report, covDir, root string) error {
	if len(r.Coverage.Files) == 0 {
		return nil
	}
	if err := ensureDir(covDir); err != nil {
		return err
	}
	if err := s.page("coverage_index.html.tmpl", filepath.Join(covDir, fileNameHTML), buildCoverageIndex(r)); err != nil {
		return err
	}
	for _, f := range r.Coverage.Files {
		view := buildCoverageFile(f, root)
		if err := s.page("coverage_file.html.tmpl", filepath.Join(covDir, view.Slug), view); err != nil {
			return err
		}
	}
	return nil
}

// renderTemplate executes a template into path. A page that fails to render
// is removed rather than left half-written; a failure of that cleanup is
// reported alongside the render error instead of being dropped.
func renderTemplate(name, path string, data any) error {
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := tmpl.ExecuteTemplate(f, name, data); err != nil {
		return errors.Join(err, f.Close(), os.Remove(path))
	}
	return f.Close()
}

// slugFor turns a file path into a stable, bounded, collision-resistant HTML
// filename. Coverage paths may contain separators, spaces, or names that map
// to the same sanitized text, so a digest suffix is part of the filename.
func slugFor(path string) string {
	const maxBaseBytes = 96
	var base strings.Builder
	for _, r := range filepath.ToSlash(path) {
		if base.Len() >= maxBaseBytes {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			base.WriteRune(r)
		default:
			base.WriteByte('_')
		}
	}
	name := strings.Trim(base.String(), "._")
	if name == "" {
		name = "source"
	}
	digest := sha256.Sum256([]byte(filepath.ToSlash(path)))
	return fmt.Sprintf("%s-%x.html", name, digest[:6])
}
