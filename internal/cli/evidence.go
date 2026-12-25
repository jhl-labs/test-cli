package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/analysis"
	"github.com/jhl-labs/test-cli/internal/model"
)

// minRunsForFlakyGate counts the current run plus the distinct historical
// observations --fail-on-flaky needs before its verdict is meaningful.
const minRunsForFlakyGate = minHistoryReportsForFlakyGate + 1

// apply enriches rep with the baseline comparison, history trends, and
// changed-line coverage that were requested. It returns ExitOK or the exit
// code of the first step that failed, after reporting it on stderr.
func (e gateEvidence) apply(rep *model.Report, sourceRoot string, failOnFlaky bool, stderr io.Writer) int {
	if e.baseline != "" {
		if err := compareBaseline(rep, e.baseline); err != nil {
			return runFailure(stderr, fmt.Errorf("baseline: %w", err))
		}
	}
	if code := e.applyHistory(rep, failOnFlaky, stderr); code != ExitOK {
		return code
	}
	if e.diffBase != "" {
		if err := analysis.AnalyzeGitChanges(rep, sourceRoot, e.diffBase); err != nil {
			return runFailure(stderr, fmt.Errorf("changed-line analysis: %w", err))
		}
	}
	return ExitOK
}

func (e gateEvidence) applyHistory(rep *model.Report, failOnFlaky bool, stderr io.Writer) int {
	if len(e.history) == 0 {
		return ExitOK
	}
	historical, err := loadHistoricalReports(e.history)
	if err != nil {
		return runFailure(stderr, fmt.Errorf("history: %w", err))
	}
	analysis.AnalyzeHistory(rep, historical)
	if failOnFlaky && rep.Quality.History.Runs < minRunsForFlakyGate {
		return usageError(stderr, fmt.Errorf("--fail-on-flaky requires two distinct historical run observations"))
	}
	return ExitOK
}

// readReport loads and normalizes a report.json document.
func readReport(path string) (*model.Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rep model.Report
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("invalid report.json: %w", err)
	}
	rep.Normalize()
	return &rep, nil
}

func loadHistoricalReports(paths []string) ([]*model.Report, error) {
	reports := make([]*model.Report, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if seen[absolute] {
			continue
		}
		seen[absolute] = true
		historical, err := readReport(absolute)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		analysis.Evaluate(historical, "")
		reports = append(reports, historical)
	}
	return reports, nil
}

func compareBaseline(current *model.Report, path string) error {
	baseline, err := readReport(path)
	if err != nil {
		return err
	}
	// Re-evaluate using the current scoring rules while preserving the static
	// inventory stored in the baseline. This keeps score deltas comparable when
	// test-cli itself has been upgraded.
	analysis.Evaluate(baseline, "")
	analysis.Compare(current, baseline)
	return nil
}

// configRelativePaths resolves relative paths against the directory of the
// config file that declared them; empty and absolute paths are kept as-is.
func configRelativePaths(paths []string, configPath string) []string {
	resolved := make([]string, 0, len(paths))
	for _, path := range paths {
		if path != "" && !filepath.IsAbs(path) && configPath != "" {
			path = filepath.Join(filepath.Dir(configPath), path)
		}
		resolved = append(resolved, path)
	}
	return resolved
}

// uniquePaths drops blank entries and paths that name the same file as an
// earlier entry, keeping the first spelling.
func uniquePaths(paths []string) stringList {
	unique := make(stringList, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		key := filepath.Clean(path)
		if absolute, err := filepath.Abs(path); err == nil {
			key = absolute
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, path)
	}
	return unique
}
