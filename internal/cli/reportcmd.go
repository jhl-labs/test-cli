package cli

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/analysis"
	"github.com/jhl-labs/test-cli/internal/model"
	"github.com/jhl-labs/test-cli/internal/report"
)

// runReport re-renders from an existing report.json without re-running tests.
func runReport(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("report", stderr)
	in := fs.String("in", "", "path to an existing report.json")
	sourceRootFlag := fs.String("source-root", "", "trusted repository root for source heatmaps and Git diff analysis")
	var cf commonFlags
	cf.bind(fs)
	pos, err := parseWithTarget(fs, args, "")
	if err != nil {
		return ExitUsage
	}
	evidence, err := reportEvidence(&cf)
	if err != nil {
		return usageError(stderr, err)
	}
	source := firstNonEmpty(*in, pos)
	if source == "" {
		fmt.Fprintln(stderr, "test-cli report: provide --in report.json (or a path argument)")
		return ExitUsage
	}
	sourceRoot, err := reportSourceRoot(*sourceRootFlag, cf.diffBase)
	if err != nil {
		return usageError(stderr, err)
	}
	rep, err := loadReportForRendering(source, sourceRoot)
	if err != nil {
		return runFailure(stderr, err)
	}
	if code := evidence.apply(rep, sourceRoot, cf.failOnFlaky, stderr); code != ExitOK {
		return code
	}
	target, err := reportRenderTarget(fs, &cf, source)
	if err != nil {
		return usageError(stderr, err)
	}
	target.root = sourceRoot
	if code := renderAll(rep, target, stdout, stderr); code != ExitOK {
		return code
	}
	return gateExitCode(rep, cf.gates(), stderr)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// reportRenderTarget resolves where and in which formats to re-render. Output
// defaults to the directory of the input report.
func reportRenderTarget(fs *flag.FlagSet, cf *commonFlags, source string) (renderTarget, error) {
	target := renderTarget{outDir: filepath.Dir(source)}
	if flagProvided(fs, flagOutputDir, flagOutputDirShort) {
		target.outDir = strings.TrimSpace(cf.outputDir)
		if target.outDir == "" {
			return target, fmt.Errorf("output directory must not be empty")
		}
	}
	var err error
	target.formats, err = resolveFormats(flagOr(fs, []string(cf.formats), reportDefaultFormats(cf.profile), flagFormat, flagFormats))
	return target, err
}

// reportEvidence validates the report flags and returns the optional evidence
// (baseline, history, diff base) the re-render should apply. Unlike the run
// commands, report takes this evidence from flags only.
func reportEvidence(cf *commonFlags) (gateEvidence, error) {
	if err := cf.validate(); err != nil {
		return gateEvidence{}, err
	}
	cf.history = uniquePaths(cf.history)
	evidence := gateEvidence{baseline: cf.baseline, history: cf.history, diffBase: cf.diffBase}
	return evidence, cf.gates().checkPrerequisites(evidence, false)
}

// reportSourceRoot resolves the optional trusted --source-root. Changed-line
// analysis reads the local repository, so it requires an explicit root.
func reportSourceRoot(flagValue, diffBase string) (string, error) {
	sourceRoot := ""
	if strings.TrimSpace(flagValue) != "" {
		var err error
		if sourceRoot, err = filepath.Abs(flagValue); err != nil {
			return "", fmt.Errorf("source root: %w", err)
		}
		if !isDir(sourceRoot) {
			return "", fmt.Errorf("source root is not a readable directory: %s", sourceRoot)
		}
	}
	if diffBase != "" && sourceRoot == "" {
		return "", fmt.Errorf("report --diff-base requires an explicit --source-root")
	}
	return sourceRoot, nil
}

// loadReportForRendering reads a previously generated report and re-evaluates
// it with the current analyzer.
func loadReportForRendering(source, sourceRoot string) (*model.Report, error) {
	rep, err := readReport(source)
	if err != nil {
		return nil, err
	}
	// Re-rendering can add the current analyzer's quality section to an older
	// report, so the emitted document follows the current schema contract.
	rep.Schema = model.SchemaID
	// The embedded root is report data, not authority to read the local
	// filesystem. Only an explicit --source-root enables source rescanning and
	// source-backed heatmaps while the original root remains report metadata.
	analysis.Evaluate(rep, sourceRoot)
	return rep, nil
}

// reportDefaultFormats returns the formats re-rendered when --format is absent.
func reportDefaultFormats(profile string) []string {
	if formats, ok := profileFormats(profile); ok {
		return formats
	}
	return []string{report.FormatStdout, report.FormatHTML, report.FormatMarkdown}
}
