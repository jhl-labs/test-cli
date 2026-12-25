package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"

	"github.com/jhl-labs/test-cli/internal/analysis"
	"github.com/jhl-labs/test-cli/internal/config"
	"github.com/jhl-labs/test-cli/internal/lang"
	"github.com/jhl-labs/test-cli/internal/model"
	"github.com/jhl-labs/test-cli/internal/runner"
	"github.com/jhl-labs/test-cli/internal/version"
)

// executeMode selects which of the run-family commands is executing.
type executeMode int

const (
	// modeRun executes the project's test commands (unless --no-run).
	modeRun executeMode = iota
	// modeIngest only normalizes existing artifacts.
	modeIngest
	// modeAnalyze performs static analysis plus opportunistic ingestion.
	modeAnalyze
)

func runRun(args []string, stdout, stderr io.Writer) int {
	return execute(args, stdout, stderr, modeRun)
}

func runIngest(args []string, stdout, stderr io.Writer) int {
	return execute(args, stdout, stderr, modeIngest)
}

// runAnalyze performs repository/test-code static analysis and opportunistically
// ingests existing artifacts, but never executes a project command.
func runAnalyze(args []string, stdout, stderr io.Writer) int {
	return execute(args, stdout, stderr, modeAnalyze)
}

// runInvocation is a parsed and validated run/ingest/analyze command line
// together with the project it targets.
type runInvocation struct {
	root  string
	cfg   config.Config
	flags commonFlags
	plan  runPlan
}

// execute is shared by run, ingest, and analyze. Ingest/analyze force --no-run.
func execute(args []string, stdout, stderr io.Writer, mode executeMode) int {
	inv, code := prepareRun(args, stderr)
	if code != ExitOK {
		return code
	}
	var logw io.Writer = stderr
	if inv.flags.quiet {
		logw = io.Discard
	}
	fmt.Fprintf(logw, "test-cli %s — %s\n", version.Short(), inv.root)
	rep, err := runInterruptibly(inv.runnerOptions(mode, logw))
	if err != nil {
		return runFailure(stderr, err)
	}
	plan := inv.plan
	if code := plan.evidence.apply(rep, inv.root, plan.gates.failOnFlaky, stderr); code != ExitOK {
		return code
	}
	if !hasEvidence(rep, mode) {
		fmt.Fprintln(stderr, "test-cli: no test results or coverage were produced")
		for _, m := range rep.Messages {
			fmt.Fprintf(stderr, "  - %s\n", m)
		}
		return ExitRunFailure
	}
	if code := renderAll(rep, renderTarget{formats: plan.formats, outDir: plan.outDir, root: inv.root}, stdout, stderr); code != ExitOK {
		return code
	}
	return gateExitCode(rep, plan.gates, stderr)
}

// prepareRun parses the command line, loads the project config, and resolves
// every setting. On failure it reports the problem on stderr and returns a
// non-OK exit code.
func prepareRun(args []string, stderr io.Writer) (*runInvocation, int) {
	inv := &runInvocation{}
	fs := newFlagSet("run", stderr)
	inv.flags.bind(fs)
	target, err := parseWithTarget(fs, args, ".")
	if err != nil {
		return nil, ExitUsage
	}
	if err := inv.flags.validate(); err != nil {
		return nil, usageError(stderr, err)
	}
	var code int
	if inv.root, inv.cfg, code = loadProject(target, stderr); code != ExitOK {
		return nil, code
	}
	applyProfile(&inv.cfg, &inv.flags)
	if err := validateCommandOverrides(inv.cfg.Commands); err != nil {
		return nil, usageError(stderr, fmt.Errorf("config: %w", err))
	}
	if inv.plan, err = (runSettings{fs: fs, flags: &inv.flags, cfg: &inv.cfg}).resolve(); err != nil {
		return nil, usageError(stderr, err)
	}
	inv.cfg.Languages = inv.plan.languages
	if inv.cfg.RiskChurnDays > 0 {
		analysis.ChurnWindowDays = inv.cfg.RiskChurnDays
	}
	return inv, ExitOK
}

func (inv *runInvocation) runnerOptions(mode executeMode, logw io.Writer) runner.Options {
	cf := &inv.flags
	return runner.Options{
		Root:           inv.root,
		OutDir:         inv.plan.outDir,
		ToolVersion:    version.Long(),
		Languages:      inv.plan.languages,
		Config:         inv.cfg,
		NoRun:          mode != modeRun || cf.noRun,
		Timeout:        cf.timeout,
		Log:            logw,
		IngestTests:    []string(cf.tests),
		IngestCoverage: []string(cf.coverage),
		// In ingest mode with explicit artifacts, don't also auto-scan the repo
		// for language toolchains — just normalize what was handed in.
		SkipDetect: mode == modeIngest && len(cf.langs) == 0 && (len(cf.tests) > 0 || len(cf.coverage) > 0),
	}
}

// runInterruptibly runs the project so that Ctrl-C / SIGTERM cancels the
// in-flight test command instead of orphaning it; a second signal restores
// default handling and terminates immediately.
func runInterruptibly(opts runner.Options) (*model.Report, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)
	return runner.Run(ctx, opts)
}

// hasEvidence reports whether the run produced anything worth rendering: test
// results, coverage, or (for analyze) a static inventory.
func hasEvidence(rep *model.Report, mode executeMode) bool {
	if rep.Test.Summary.Total != 0 || rep.Coverage.Summary.Lines.Total != 0 {
		return true
	}
	return mode == modeAnalyze && rep.Quality.Static.SourceFiles+rep.Quality.Static.TestFiles != 0
}

func validateCommandOverrides(overrides map[string][][]string) error {
	languages := make([]string, 0, len(overrides))
	for language := range overrides {
		languages = append(languages, language)
	}
	sort.Strings(languages)
	for _, language := range languages {
		if lang.Get(language) == nil {
			return fmt.Errorf("command override uses unknown language %q", language)
		}
		for i, argv := range overrides[language] {
			if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
				return fmt.Errorf("command override %s[%d] has no executable", language, i)
			}
		}
	}
	return nil
}
