package report

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

type coverageTreeRow struct {
	Path     string
	Label    string
	Slug     string
	Depth    int
	Indent   int
	IsDir    bool
	Files    int
	Covered  int
	Total    int
	Pct      string
	PctNum   float64
	Grade    string
	Branches model.Metric
}

// treeRootPath is the synthetic directory that aggregates every file.
const treeRootPath = "."

// treeIndentPx is the horizontal indent, in pixels, per tree depth level.
const treeIndentPx = 18

type coverageAggregate struct {
	lines    model.Metric
	branches model.Metric
	files    int
}

func (a *coverageAggregate) add(f model.FileCoverage) {
	a.files++
	addMetric(&a.lines, f.Lines)
	addMetric(&a.branches, f.Branches)
}

// addMetric accumulates src's raw counts into dst; Pct is left for Recompute.
func addMetric(dst *model.Metric, src model.Metric) {
	dst.Covered += src.Covered
	dst.Total += src.Total
}

// coverageTreeEntry is one node of the coverage tree before rendering: a
// directory aggregate, or a file when file is set.
type coverageTreeEntry struct {
	path string
	file *model.FileCoverage
	dir  *coverageAggregate
}

func (e coverageTreeEntry) isDir() bool { return e.dir != nil }

// buildCoverageTree flattens the covered files into a depth-first directory
// tree whose directory rows carry the rolled-up coverage of everything below.
func buildCoverageTree(files []model.FileCoverage) []coverageTreeRow {
	prefix := commonCoveragePrefix(files)
	dirs := aggregateCoverageDirs(files, prefix)
	entries := make([]coverageTreeEntry, 0, len(dirs)+len(files))
	for path, aggregate := range dirs {
		entries = append(entries, coverageTreeEntry{path: path, dir: aggregate})
	}
	for i := range files {
		entries = append(entries, coverageTreeEntry{path: trimCoveragePrefix(files[i].Path, prefix), file: &files[i]})
	}
	sort.SliceStable(entries, func(i, j int) bool { return treeEntryLess(entries[i], entries[j]) })
	rows := make([]coverageTreeRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, entry.row())
	}
	return rows
}

// aggregateCoverageDirs sums each file into the root and every ancestor
// directory of its prefix-trimmed path.
func aggregateCoverageDirs(files []model.FileCoverage, prefix string) map[string]*coverageAggregate {
	dirs := map[string]*coverageAggregate{treeRootPath: {}}
	for _, f := range files {
		parts := strings.Split(trimCoveragePrefix(f.Path, prefix), "/")
		dirs[treeRootPath].add(f)
		for i := 1; i < len(parts); i++ {
			parent := strings.Join(parts[:i], "/")
			if dirs[parent] == nil {
				dirs[parent] = &coverageAggregate{}
			}
			dirs[parent].add(f)
		}
	}
	return dirs
}

// treeEntryLess orders the root first, then by path, with a directory ahead
// of a file of the same path.
func treeEntryLess(a, b coverageTreeEntry) bool {
	if a.path == treeRootPath {
		return true
	}
	if b.path == treeRootPath {
		return false
	}
	if a.path != b.path {
		return a.path < b.path
	}
	return a.isDir()
}

func (e coverageTreeEntry) row() coverageTreeRow {
	label, depth := e.path, 0
	if e.path != treeRootPath {
		label = filepath.Base(e.path)
		depth = strings.Count(e.path, "/") + 1
	}
	row := coverageTreeRow{Path: e.path, Label: label, Depth: depth, Indent: depth * treeIndentPx}
	lines := e.metrics(&row)
	row.Covered, row.Total = lines.Covered, lines.Total
	row.Pct, row.PctNum, row.Grade = pct1(lines.Pct), lines.Pct, gradeClass(lines.Pct)
	return row
}

// metrics fills the kind-specific columns of row (directory roll-up or file
// link and branches) and returns the line metric the shared columns derive
// from.
func (e coverageTreeEntry) metrics(row *coverageTreeRow) model.Metric {
	if e.isDir() {
		e.dir.lines.Recompute()
		e.dir.branches.Recompute()
		row.IsDir, row.Files, row.Branches = true, e.dir.files, e.dir.branches
		return e.dir.lines
	}
	row.Slug, row.Branches = slugFor(e.file.Path), e.file.Branches
	return e.file.Lines
}
