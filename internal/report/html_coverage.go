package report

import (
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

type coverageIndexView struct {
	pageMeta
	Summary   model.CoverageSummary
	LineGrade string
	Files     []fileRow
	Tree      []coverageTreeRow
}

func buildCoverageIndex(r *model.Report) coverageIndexView {
	v := coverageIndexView{
		pageMeta:  newPageMeta(r),
		Summary:   r.Coverage.Summary,
		LineGrade: gradeClass(r.Coverage.Summary.Lines.Pct),
	}
	prefix := commonCoveragePrefix(r.Coverage.Files)
	for _, f := range r.Coverage.Files {
		row := newFileRow(f)
		row.Label = trimCoveragePrefix(f.Path, prefix)
		row.Weight = max(1, int(math.Sqrt(float64(max(1, f.Lines.Total)))))
		v.Files = append(v.Files, row)
	}
	v.Tree = buildCoverageTree(r.Coverage.Files)
	return v
}

// maxSourceFileBytes caps the size of a source file inlined into a heatmap page.
const maxSourceFileBytes = 2 * 1024 * 1024

// commonCoveragePrefix returns the directory prefix shared by every covered
// file (with a trailing slash), or "" when it is not worth trimming.
func commonCoveragePrefix(files []model.FileCoverage) string {
	if len(files) < 2 {
		return ""
	}
	common := strings.Split(strings.TrimPrefix(filepath.ToSlash(files[0].Path), "./"), "/")
	common = common[:max(0, len(common)-1)] // directories only
	for _, f := range files[1:] {
		parts := strings.Split(strings.TrimPrefix(filepath.ToSlash(f.Path), "./"), "/")
		limit := min(len(common), max(0, len(parts)-1))
		i := 0
		for i < limit && common[i] == parts[i] {
			i++
		}
		common = common[:i]
		if len(common) == 0 {
			return ""
		}
	}
	// Keep a single meaningful top-level directory such as src/ or app/.
	if len(common) < 2 {
		return ""
	}
	return strings.Join(common, "/") + "/"
}

func trimCoveragePrefix(path, prefix string) string {
	p := strings.TrimPrefix(filepath.ToSlash(path), "./")
	if prefix != "" {
		p = strings.TrimPrefix(p, prefix)
	}
	return p
}

type coverageFileView struct {
	Path      string
	Slug      string
	Summary   model.Metric
	Branches  model.Metric
	LineGrade string
	Lines     []lineRow
	HasSource bool
}

type lineRow struct {
	Number int
	Hits   int
	Class  string // hit / miss / neutral
	Code   string
}

func buildCoverageFile(f model.FileCoverage, root string) coverageFileView {
	v := coverageFileView{
		Path:      f.Path,
		Slug:      slugFor(f.Path),
		Summary:   f.Lines,
		Branches:  f.Branches,
		LineGrade: gradeClass(f.Lines.Pct),
	}
	hits := map[int]int{}
	for _, lh := range f.LineHits {
		hits[lh.Line] = lh.Hits
	}

	src := readSource(root, f.Path)
	if len(src) > 0 {
		v.HasSource = true
		for i, code := range src {
			ln := i + 1
			v.Lines = append(v.Lines, lineRow{Number: ln, Hits: hitOrNeg(hits, ln), Class: classFor(hits, ln), Code: code})
		}
	} else {
		// No source available: render only instrumented lines with hit counts.
		for _, lh := range f.LineHits {
			v.Lines = append(v.Lines, lineRow{Number: lh.Line, Hits: lh.Hits, Class: classForHits(lh.Hits)})
		}
	}
	return v
}

// readSource returns the lines of the source file a coverage path refers to,
// or nil when it cannot be read safely.
//
// It resolves only beneath root while progressively trimming leading segments.
// This resolves Go coverage import paths (e.g.
// "github.com/org/repo/internal/x.go") and other prefixed paths against the
// repository-relative source file ("internal/x.go") without allowing an
// artifact path or symlink to read files outside the analyzed repository.
func readSource(root, path string) []string {
	if strings.TrimSpace(root) == "" || !supportedSourcePath(path) {
		return nil
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	rootResolved, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return nil
	}
	segments := strings.Split(filepath.ToSlash(path), "/")
	for i := range segments {
		candidate := filepath.Join(rootAbs, filepath.FromSlash(strings.Join(segments[i:], "/")))
		if !pathWithinRoot(rootAbs, candidate) {
			continue
		}
		if data, ok := readRegularFileWithin(rootResolved, candidate); ok {
			return strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		}
	}
	return nil
}

// readRegularFileWithin reads candidate only when, after resolving symlinks,
// it is a regular file of bounded size that still lies beneath rootResolved.
func readRegularFileWithin(rootResolved, candidate string) ([]byte, bool) {
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil || !pathWithinRoot(rootResolved, resolved) {
		return nil, false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSourceFileBytes {
		return nil, false
	}
	data, err := os.ReadFile(resolved)
	return data, err == nil
}

func supportedSourcePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".py", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".go", ".rs", ".cs", ".java", ".kt", ".kts":
		return true
	default:
		return false
	}
}

// relWithinRoot returns path relative to root, and whether path is root
// itself or lies beneath it.
func relWithinRoot(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func pathWithinRoot(root, path string) bool {
	_, ok := relWithinRoot(root, path)
	return ok
}

func hitOrNeg(hits map[int]int, ln int) int {
	if h, ok := hits[ln]; ok {
		return h
	}
	return -1
}

func classFor(hits map[int]int, ln int) string {
	h, ok := hits[ln]
	if !ok {
		return "neutral"
	}
	return classForHits(h)
}

func classForHits(h int) string {
	if h > 0 {
		return "hit"
	}
	if h == 0 {
		return "miss"
	}
	return "neutral"
}
