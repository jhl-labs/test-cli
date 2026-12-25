package analysis

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

const maxUncoveredChangeLines = 200

// AnalyzeGitChanges reads the working tree diff relative to base and attaches
// changed-line coverage evidence to current. The diff includes committed,
// staged, unstaged, and untracked files scoped to root.
func AnalyzeGitChanges(current *model.Report, root, base string) error {
	changed, err := GitChangedLines(root, base)
	if err != nil {
		return err
	}
	analyzeChanges(current, root, base, changed)
	return nil
}

// AnalyzeChanges intersects changed production lines with portable line-hit
// coverage. Test and non-source files remain part of FilesChanged but do not
// enter patch-coverage metrics.
func AnalyzeChanges(current *model.Report, base string, changed map[string][]int) {
	analyzeChanges(current, current.Root, base, changed)
}

func analyzeChanges(current *model.Report, sourceRoot, base string, changed map[string][]int) {
	result := &model.ChangeAnalysis{Base: base}
	paths := make([]string, 0, len(changed))
	for path, lines := range changed {
		if ignoredChangePath(path) || len(uniquePositiveLines(lines)) == 0 {
			continue
		}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	result.FilesChanged = len(paths)
	for _, path := range paths {
		language := sourceLanguage(path)
		if language == "" || isTestFile(path, language) {
			continue
		}
		file := changedFileResult(current.Coverage.Files, sourceRoot, path, uniquePositiveLines(changed[path]))
		addChangedFile(result, file)
	}
	result.CoveragePct = coveragePercent(result.CoveredLines, result.CoverableLines)
	sort.SliceStable(result.Files, func(i, j int) bool { return changedFileBefore(result.Files[i], result.Files[j]) })
	current.Quality.Changes = result
	replaceDerivedFindings(&current.Quality, changeFindings(result), prefixChange)
}

// changedFileResult intersects the changed lines of one production source file
// with its line-hit coverage, when the report has any for it.
func changedFileResult(coverageFiles []model.FileCoverage, sourceRoot, path string, lines []int) model.ChangedFileCoverage {
	language := sourceLanguage(path)
	file := model.ChangedFileCoverage{Path: normalizedChangePath(path), Language: language, ChangedLines: len(lines)}
	coverage, matched := changedFileCoverage(path, coverageFiles)
	file.CoverageReported = matched && len(coverage.LineHits) > 0
	file.CoverageRequired = file.CoverageReported || coverageExpected(sourceRoot, path, language)
	if !file.CoverageReported {
		file.UnmappedLines = len(lines)
		return file
	}
	file.CoveragePath = coverage.Path
	tallyChangedLines(&file, coverage.LineHits, lines)
	file.CoveragePct = coveragePercent(file.CoveredLines, file.CoverableLines)
	return file
}

// tallyChangedLines classifies each changed line as covered, uncovered, or
// unmapped (not instrumented) from the file's line hits.
func tallyChangedLines(file *model.ChangedFileCoverage, lineHits []model.LineHit, lines []int) {
	hits := map[int]int{}
	for _, hit := range lineHits {
		hits[hit.Line] = hit.Hits
	}
	for _, line := range lines {
		hit, coverable := hits[line]
		switch {
		case !coverable || hit < 0:
			file.UnmappedLines++
		case hit > 0:
			file.CoverableLines++
			file.CoveredLines++
		default:
			file.CoverableLines++
			file.UncoveredLines++
			if len(file.UncoveredLineNumbers) < maxUncoveredChangeLines {
				file.UncoveredLineNumbers = append(file.UncoveredLineNumbers, line)
			}
		}
	}
}

// addChangedFile appends one file's result and folds it into the totals.
func addChangedFile(result *model.ChangeAnalysis, file model.ChangedFileCoverage) {
	result.SourceFilesChanged++
	result.ChangedLines += file.ChangedLines
	result.UnmappedLines += file.UnmappedLines
	result.CoverableLines += file.CoverableLines
	result.CoveredLines += file.CoveredLines
	result.UncoveredLines += file.UncoveredLines
	if file.CoverageRequired && !file.CoverageReported {
		result.FilesWithoutCoverage++
	}
	result.Files = append(result.Files, file)
}

// changedFileBefore ranks files missing required evidence first, then by
// uncovered and changed line counts.
func changedFileBefore(a, b model.ChangedFileCoverage) bool {
	aMissing := a.CoverageRequired && !a.CoverageReported
	bMissing := b.CoverageRequired && !b.CoverageReported
	if aMissing != bMissing {
		return aMissing
	}
	if a.UncoveredLines != b.UncoveredLines {
		return a.UncoveredLines > b.UncoveredLines
	}
	if a.ChangedLines != b.ChangedLines {
		return a.ChangedLines > b.ChangedLines
	}
	return a.Path < b.Path
}

func changedFileCoverage(path string, files []model.FileCoverage) (model.FileCoverage, bool) {
	wanted := normalizedChangePath(path)
	candidates := make([]string, len(files))
	for i, file := range files {
		candidates[i] = normalizedChangePath(file.Path)
		if candidates[i] == wanted {
			return file, true
		}
	}
	if i, ok := uniqueSuffixMatch(candidates, wanted); ok {
		return files[i], true
	}
	return model.FileCoverage{}, false
}

// uniqueSuffixMatch returns the index of the only candidate that equals
// wanted up to extra leading path components on either side. Two candidates
// mean no answer: guessing would attribute one file's evidence to another.
func uniqueSuffixMatch(candidates []string, wanted string) (int, bool) {
	match, matches := -1, 0
	for i, candidate := range candidates {
		if strings.HasSuffix(candidate, "/"+wanted) || strings.HasSuffix(wanted, "/"+candidate) {
			match = i
			matches++
		}
	}
	return match, matches == 1
}

func normalizedChangePath(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	path = filepath.ToSlash(filepath.Clean(strings.TrimSpace(path)))
	return strings.TrimPrefix(path, "./")
}

func ignoredChangePath(path string) bool {
	for _, segment := range strings.Split(normalizedChangePath(path), "/") {
		if ignoredDir(segment) {
			return true
		}
	}
	return false
}

// uniquePositiveLines returns the valid (1-based) line numbers in ascending
// order without duplicates.
func uniquePositiveLines(lines []int) []int {
	out := slices.DeleteFunc(slices.Clone(lines), func(line int) bool { return line <= 0 })
	slices.Sort(out)
	return slices.Compact(out)
}

func coveragePercent(covered, total int) float64 {
	if total == 0 {
		return 0
	}
	return math.Round(float64(covered)/float64(total)*1000) / 10
}

// Change-coverage diagnostic thresholds.
const changeCoverageTargetPct = 80
const changeCoverageHighPct = 50
const largeChangeLines = 500
const categoryChange = "change"

func changeFindings(changes *model.ChangeAnalysis) []model.QualityFinding {
	var out []model.QualityFinding
	if changes.FilesWithoutCoverage > 0 {
		out = append(out, model.QualityFinding{ID: "CHG-001", Severity: severityHigh, Category: categoryChange, Title: "Changed source lacks line-level coverage evidence", Detail: "One or more changed production files could not be matched to line-hit coverage.", Evidence: fmt.Sprintf("%d of %d changed source file(s)", changes.FilesWithoutCoverage, changes.SourceFilesChanged), Recommendation: "Make the coverage tool include these files and emit line-level data before treating aggregate coverage as sufficient."})
	}
	if changes.CoverableLines > 0 && changes.CoveragePct < changeCoverageTargetPct {
		severity := severityIf(changes.CoveragePct < changeCoverageHighPct, severityHigh, severityMedium)
		out = append(out, model.QualityFinding{ID: "CHG-002", Severity: severity, Category: categoryChange, Title: "Changed-line coverage is below target", Detail: "Executable lines introduced or modified by this change are not sufficiently exercised.", Evidence: fmt.Sprintf("%.1f%% (%d/%d changed executable lines)", changes.CoveragePct, changes.CoveredLines, changes.CoverableLines), Recommendation: "Start with the listed uncovered changed lines and add behavior-focused tests for the new branches, boundaries, and failure paths."})
	}
	if changes.ChangedLines >= largeChangeLines {
		out = append(out, model.QualityFinding{ID: "CHG-003", Severity: severityMedium, Category: categoryChange, Title: "Large production change surface", Detail: "The change modifies a large number of production source lines, increasing review and regression risk.", Evidence: fmt.Sprintf("%d lines across %d source files", changes.ChangedLines, changes.SourceFilesChanged), Recommendation: "Split independent behavior where practical and ensure reviewers can map each change cluster to focused tests."})
	}
	return out
}
