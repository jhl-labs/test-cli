// Package cli implements the command-line interface. Dispatch is a simple
// switch (no third-party framework), mirroring the conventions of the sibling
// security-cli so the two tools feel identical to operators and AI agents.
package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/jhl-labs/test-cli/internal/version"
)

// Exit codes. These are a stable contract for CI and AI agents.
const (
	// ExitOK means success: tests green and every enabled gate satisfied.
	ExitOK = 0
	// ExitTestFailure means tests failed or a coverage/quality gate was missed.
	ExitTestFailure = 1
	// ExitUsage means the arguments or configuration values were invalid.
	ExitUsage = 2
	// ExitRunFailure means the run could not produce or parse its artifacts.
	ExitRunFailure = 3
	// ExitEnvironment means a required toolchain is missing from the environment.
	ExitEnvironment = 4
)

// commandFunc runs one subcommand with its own arguments and returns the
// process exit code.
type commandFunc func(args []string, stdout, stderr io.Writer) int

// Run is the entry point. It returns a process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printHelp(stdout)
		return ExitOK
	}
	name, rest := args[0], args[1:]
	switch name {
	case "-h", "--help", "help":
		return runWithoutArguments("help", rest, stderr, func() { printHelp(stdout) })
	case "-v", "--version", "version":
		return runWithoutArguments("version", rest, stderr, func() { fmt.Fprintln(stdout, version.String()) })
	}
	if command := subcommand(name); command != nil {
		return command(rest, stdout, stderr)
	}
	fmt.Fprintf(stderr, "test-cli: unknown command %q\n\n", name)
	printHelp(stderr)
	return ExitUsage
}

// runWithoutArguments runs an informational command that takes no arguments.
func runWithoutArguments(name string, rest []string, stderr io.Writer, action func()) int {
	if len(rest) != 0 {
		fmt.Fprintf(stderr, "test-cli: %s does not accept positional arguments\n", name)
		return ExitUsage
	}
	action()
	return ExitOK
}

// subcommand maps a command name (or alias) to its implementation; it returns
// nil for unknown names.
func subcommand(name string) commandFunc {
	switch name {
	case "run", "scan", "diagnose":
		// scan/diagnose are accepted aliases so the GitHub Action's default
		// `diagnose` command works unchanged.
		return runRun
	case "analyze", "inspect":
		return runAnalyze
	case "ingest":
		return runIngest
	case "report":
		return runReport
	case "detect":
		return runDetect
	case "doctor":
		return runDoctor
	case "generate-skill":
		return runGenerateSkill
	}
	return nil
}

func printHelp(w io.Writer) {
	fmt.Fprint(w, strings.TrimLeft(`
test-cli `+version.Short()+` — standardized test, coverage & QA diagnostics across languages

USAGE
  test-cli <command> [target] [flags]

COMMANDS
  run             Detect languages, run tests with coverage, write reports
  analyze         Statically inspect test code and ingest existing artifacts; do not run tests
  ingest          Build reports from existing artifacts (JUnit/Cobertura/LCOV/JaCoCo/go)
  report          Re-render reports from a previously generated report.json
  detect          Report which languages/toolchains are detected
  doctor          Check required runners, coverage plugins, and reporters
  generate-skill  Emit an AI-agent skill describing how to drive test-cli
  version         Print version information
  help            Show this help

COMMON FLAGS
  -o, --output-dir DIR   Output directory for reports (default reports/test)
      --format FORMAT     Report format, repeatable: json,junit,cobertura,markdown,html,stdout
      --lang LANG         Restrict to a language, repeatable: python,typescript,go,rust,csharp,java
      --profile NAME      Preset: default | ci | release
      --fail-under PCT     Fail if total line coverage < PCT
      --fail-quality SCORE Fail if the standardized quality score < SCORE
      --baseline FILE      Compare with an existing report.json
      --fail-on-regression Fail if the baseline comparison detects regression
      --history FILE       Add a prior report.json for trends/flaky analysis; repeatable
      --fail-on-flaky      Fail when at least 3-run evidence identifies flaky tests
      --diff-base REF      Analyze changed-line coverage relative to a Git ref
      --fail-diff-coverage PCT Fail if changed executable-line coverage < PCT
      --no-run            Do not execute tests; only ingest existing artifacts
      --quiet             Suppress progress logging

REPORT FLAGS
      --source-root DIR    Trusted repository root for source heatmaps and Git diff analysis

EXIT CODES
  0 success   1 test failure / coverage gate   2 usage   3 run failure   4 environment

EXAMPLES
  test-cli run . --format stdout,json,html
  test-cli run . --lang go --fail-under 80
  test-cli analyze . --format stdout,json,html --fail-quality 60
  test-cli run . --baseline reports/main/report.json --fail-on-regression
  test-cli run . --history reports/run-1.json --history reports/run-2.json --fail-on-flaky
  test-cli run . --diff-base origin/main --fail-diff-coverage 80
  test-cli ingest --tests junit.xml --coverage coverage.xml -o reports/test
  test-cli report --in reports/test/report.json --source-root . --format html
  test-cli generate-skill --out .claude/skills

Supported languages: python, typescript, go, rust, csharp, java
`, "\n"))
}
