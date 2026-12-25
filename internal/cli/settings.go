package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/config"
	"github.com/jhl-labs/test-cli/internal/lang"
)

// runPlan is the fully resolved (flags over config over defaults) description
// of one run/ingest/analyze invocation.
type runPlan struct {
	languages []string
	evidence  gateEvidence
	gates     gateThresholds
	outDir    string
	formats   []string
}

// runSettings resolves each run setting from the command line when the flag
// was given and from the project config otherwise.
type runSettings struct {
	fs    *flag.FlagSet
	flags *commonFlags
	cfg   *config.Config
}

func (s runSettings) resolve() (runPlan, error) {
	var plan runPlan
	var err error
	if plan.languages, err = s.languages(); err != nil {
		return plan, err
	}
	plan.evidence = s.evidence()
	plan.gates = s.gates()
	if err := plan.gates.checkPrerequisites(plan.evidence, true); err != nil {
		return plan, err
	}
	if !plan.gates.inRange() {
		return plan, fmt.Errorf("configured coverage and quality thresholds must be between 0 and 100")
	}
	if plan.outDir, err = s.outputDir(); err != nil {
		return plan, err
	}
	plan.formats, err = resolveFormats(flagOr(s.fs, []string(s.flags.formats), s.cfg.Formats, flagFormat, flagFormats))
	return plan, err
}

func (s runSettings) languages() ([]string, error) {
	if flagProvided(s.fs, flagLang, flagLanguage) && len(s.flags.langs) == 0 {
		return nil, fmt.Errorf("language must not be empty")
	}
	selected := flagOr(s.fs, []string(s.flags.langs), s.cfg.Languages, flagLang, flagLanguage)
	return normalizeSelection(selected, lang.Names(), "language")
}

func (s runSettings) evidence() gateEvidence {
	configBaseline := configRelativePaths([]string{s.cfg.Baseline}, s.cfg.Path)[0]
	history := flagOr(s.fs, []string(s.flags.history), configRelativePaths(s.cfg.History, s.cfg.Path), flagHistory)
	return gateEvidence{
		baseline: flagOr(s.fs, s.flags.baseline, configBaseline, flagBaseline),
		history:  uniquePaths(history),
		diffBase: flagOr(s.fs, s.flags.diffBase, s.cfg.DiffBase, flagDiffBase),
	}
}

func (s runSettings) gates() gateThresholds {
	return gateThresholds{
		failUnder:        flagOr(s.fs, s.flags.failUnder, s.cfg.FailUnder, flagFailUnder),
		failQuality:      flagOr(s.fs, s.flags.failQuality, s.cfg.FailQuality, flagFailQuality),
		failDiffCoverage: flagOr(s.fs, s.flags.failDiffCoverage, s.cfg.FailDiffCoverage, flagFailDiffCoverage),
		failOnRegression: flagOr(s.fs, s.flags.failOnRegression, s.cfg.FailOnRegression, flagFailOnRegression),
		failOnFlaky:      flagOr(s.fs, s.flags.failOnFlaky, s.cfg.FailOnFlaky, flagFailOnFlaky),
	}
}

// outputDir resolves the report directory. A relative --output-dir is resolved
// against the current working directory (standard tool behavior), NOT against
// the target being tested. This keeps `test-cli run subdir -o reports/test`
// writing to ./reports/test even when the target is a subdirectory.
func (s runSettings) outputDir() (string, error) {
	outDir := strings.TrimSpace(flagOr(s.fs, s.flags.outputDir, s.cfg.OutputDir, flagOutputDir, flagOutputDirShort))
	if outDir == "" {
		return "", fmt.Errorf("output directory must not be empty")
	}
	if !filepath.IsAbs(outDir) {
		if wd, err := os.Getwd(); err == nil {
			outDir = filepath.Join(wd, outDir)
		}
	}
	return outDir, nil
}
