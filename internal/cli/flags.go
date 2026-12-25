package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jhl-labs/test-cli/internal/config"
	"github.com/jhl-labs/test-cli/internal/report"
)

// Flag names that are both registered and later queried with flagProvided.
const (
	flagOutputDir        = "output-dir"
	flagOutputDirShort   = "o"
	flagFormat           = "format"
	flagFormats          = "formats"
	flagLang             = "lang"
	flagLanguage         = "language"
	flagFailUnder        = "fail-under"
	flagFailQuality      = "fail-quality"
	flagBaseline         = "baseline"
	flagFailOnRegression = "fail-on-regression"
	flagHistory          = "history"
	flagFailOnFlaky      = "fail-on-flaky"
	flagDiffBase         = "diff-base"
	flagFailDiffCoverage = "fail-diff-coverage"
)

// Profile presets selectable with --profile.
const (
	profileDefault = "default"
	profileCI      = "ci"
	profileRelease = "release"
)

const (
	defaultCommandTimeout = 20 * time.Minute
	maxPercent            = 100
)

// stringList is a repeatable string flag (e.g. --format a --format b) that also
// accepts comma-separated values (--format a,b).
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

// Set appends every non-empty comma-separated part of v.
func (s *stringList) Set(v string) error {
	for part := range strings.SplitSeq(v, ",") {
		if p := strings.TrimSpace(part); p != "" {
			*s = append(*s, p)
		}
	}
	return nil
}

type commonFlags struct {
	outputDir        string
	formats          stringList
	langs            stringList
	profile          string
	failUnder        float64
	failQuality      int
	baseline         string
	failOnRegression bool
	history          stringList
	failOnFlaky      bool
	diffBase         string
	failDiffCoverage float64
	noRun            bool
	quiet            bool
	timeout          time.Duration
	tests            stringList
	coverage         stringList
}

func (cf *commonFlags) bind(fs *flag.FlagSet) {
	fs.StringVar(&cf.outputDir, flagOutputDir, "", "output directory for reports")
	fs.StringVar(&cf.outputDir, flagOutputDirShort, "", "output directory for reports (shorthand)")
	fs.Var(&cf.formats, flagFormat, "report format (repeatable / comma-separated)")
	fs.Var(&cf.formats, flagFormats, "alias of --format")
	fs.Var(&cf.langs, flagLang, "restrict to language (repeatable)")
	fs.Var(&cf.langs, flagLanguage, "alias of --lang")
	fs.StringVar(&cf.profile, "profile", profileDefault, "preset: default | ci | release")
	fs.Float64Var(&cf.failUnder, flagFailUnder, 0, "fail if total line coverage < PCT")
	fs.IntVar(&cf.failQuality, flagFailQuality, 0, "fail if standardized quality score < SCORE")
	fs.StringVar(&cf.baseline, flagBaseline, "", "compare against an existing report.json")
	fs.BoolVar(&cf.failOnRegression, flagFailOnRegression, false, "fail when comparison against --baseline regresses")
	fs.Var(&cf.history, flagHistory, "prior report.json for trends/flaky analysis (repeatable)")
	fs.BoolVar(&cf.failOnFlaky, flagFailOnFlaky, false, "fail when repeated history identifies flaky tests")
	fs.StringVar(&cf.diffBase, flagDiffBase, "", "Git ref for changed-line coverage analysis")
	fs.Float64Var(&cf.failDiffCoverage, flagFailDiffCoverage, 0, "fail if changed executable-line coverage < PCT")
	fs.BoolVar(&cf.noRun, "no-run", false, "do not execute tests; ingest existing artifacts")
	fs.BoolVar(&cf.quiet, "quiet", false, "suppress progress logging")
	fs.DurationVar(&cf.timeout, "timeout", defaultCommandTimeout, "per-command timeout")
	fs.Var(&cf.tests, "tests", "explicit test artifact to ingest (repeatable)")
	fs.Var(&cf.coverage, "coverage", "explicit coverage artifact to ingest (repeatable)")
}

// gates returns the gate thresholds exactly as given on the command line.
func (cf *commonFlags) gates() gateThresholds {
	return gateThresholds{
		failUnder:        cf.failUnder,
		failQuality:      cf.failQuality,
		failDiffCoverage: cf.failDiffCoverage,
		failOnRegression: cf.failOnRegression,
		failOnFlaky:      cf.failOnFlaky,
	}
}

// validate rejects flag values that are invalid regardless of the project.
func (cf *commonFlags) validate() error {
	if !validProfile(cf.profile) {
		return fmt.Errorf("unknown profile %q (expected default, ci, or release)", cf.profile)
	}
	if cf.timeout < 0 {
		return fmt.Errorf("timeout must not be negative")
	}
	if !cf.gates().inRange() {
		return fmt.Errorf("coverage and quality thresholds must be between 0 and 100")
	}
	return nil
}

// newFlagSet creates a flag set that reports parse errors on stderr and leaves
// the exit code to the caller.
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// usageError prints a diagnostic and returns ExitUsage.
func usageError(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "test-cli: %v\n", err)
	return ExitUsage
}

// runFailure prints a diagnostic and returns ExitRunFailure.
func runFailure(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "test-cli: %v\n", err)
	return ExitRunFailure
}

// parseWithTarget parses flags that may appear either before OR after a single
// positional target argument. The stdlib flag package stops at the first
// non-flag token, so `run . --profile ci` would otherwise drop --profile; we
// recover by re-parsing the tokens that follow the positional.
func parseWithTarget(fs *flag.FlagSet, args []string, def string) (string, error) {
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	target := def
	if rest := fs.Args(); len(rest) > 0 {
		target = rest[0]
		if err := fs.Parse(rest[1:]); err != nil {
			return "", err
		}
		if extra := fs.Args(); len(extra) > 0 {
			return "", fmt.Errorf("unexpected positional argument %q", extra[0])
		}
	}
	return target, nil
}

func flagProvided(fs *flag.FlagSet, names ...string) bool {
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[name] = true
	}
	found := false
	fs.Visit(func(f *flag.Flag) {
		if wanted[f.Name] {
			found = true
		}
	})
	return found
}

// flagOr returns the flag value when any of the named flags was given on the
// command line and the configured fallback otherwise.
func flagOr[T any](fs *flag.FlagSet, flagValue, fallback T, names ...string) T {
	if flagProvided(fs, names...) {
		return flagValue
	}
	return fallback
}

func validProfile(profile string) bool {
	return profile == profileDefault || profile == profileCI || profile == profileRelease
}

// profileFormats returns the report formats a non-default profile implies.
func profileFormats(profile string) ([]string, bool) {
	switch profile {
	case profileCI:
		return []string{report.FormatStdout, report.FormatJSON, report.FormatJUnit, report.FormatCobertura, report.FormatHTML}, true
	case profileRelease:
		return []string{report.FormatJSON, report.FormatJUnit, report.FormatCobertura, report.FormatMarkdown, report.FormatHTML}, true
	}
	return nil, false
}

// applyProfile adjusts defaults based on the chosen preset.
func applyProfile(cfg *config.Config, cf *commonFlags) {
	if cfg.HasExplicitFormats() {
		return
	}
	if formats, ok := profileFormats(cf.profile); ok {
		cfg.Formats = formats
	}
}

// resolveFormats validates and de-duplicates the requested report formats.
func resolveFormats(formats []string) ([]string, error) {
	formats, err := normalizeSelection(formats, append([]string{report.FormatStdout}, report.AllFormats...), "format")
	if err != nil {
		return nil, err
	}
	if len(formats) == 0 {
		return nil, fmt.Errorf("at least one report format is required")
	}
	return formats, nil
}

func normalizeSelection(values, allowed []string, label string) ([]string, error) {
	valid := make(map[string]bool, len(allowed))
	for _, value := range allowed {
		valid[value] = true
	}
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, fmt.Errorf("%s must not be empty", label)
		}
		if !valid[value] {
			return nil, fmt.Errorf("unknown %s %q", label, value)
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out, nil
}
