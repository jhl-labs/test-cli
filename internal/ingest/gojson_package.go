package ingest

import (
	"strings"
	"time"

	"github.com/jhl-labs/test-cli/internal/model"
)

// goPackageRun is everything observed for one package.
type goPackageRun struct {
	cases       map[string]*goCaseRun
	tests       []string // test names in first-seen order
	output      strings.Builder
	failed      bool
	failedBuild string // import path of the build that broke the package
}

// goCaseRun is everything observed for one test of a package.
type goCaseRun struct {
	result   model.TestCase
	output   strings.Builder
	started  time.Time
	terminal bool
}

func (p *goPackageRun) recordPackageEvent(ev goTestEvent) {
	switch ev.Action {
	case goActionOutput:
		p.output.WriteString(ev.Output)
	case goActionFail:
		p.failed = true
		if ev.FailedBuild != "" {
			p.failedBuild = ev.FailedBuild
		}
	}
}

func (p *goPackageRun) caseRun(pkg, test string) *goCaseRun {
	run := p.cases[test]
	if run == nil {
		run = &goCaseRun{result: model.TestCase{Name: test, Classname: pkg, Status: model.StatusError}}
		p.cases[test] = run
		p.tests = append(p.tests, test)
	}
	return run
}

func (p *goPackageRun) testCases() []model.TestCase {
	var cases []model.TestCase
	for _, test := range p.tests {
		cases = append(cases, p.cases[test].testCase())
	}
	return cases
}

// processFailure describes a package that failed without any failing test
// (build failure, panic in init/TestMain, os.Exit) as a synthetic error case.
func (p *goPackageRun) processFailure(pkg, compilerOutput string) model.TestCase {
	detail := strings.TrimSpace(p.output.String())
	message := firstLine(detail)
	if message == "" || message == "FAIL" {
		message = "package test process failed"
	}
	if compilerOutput != "" {
		// Surface the compiler diagnostics instead of the bare
		// "[build failed]" frame so the cause is actionable.
		detail = compilerOutput
		message = "build failed"
		if diagnostic := firstDiagnosticLine(detail); diagnostic != "" {
			message += ": " + diagnostic
		}
	}
	return model.TestCase{
		Name: "[package]", Classname: pkg, Status: model.StatusError,
		Message: message, Detail: detail,
	}
}

func (c *goCaseRun) recordEvent(ev goTestEvent) {
	switch ev.Action {
	case goActionRun:
		if !ev.Time.IsZero() {
			c.started = ev.Time
		}
	case goActionOutput:
		c.output.WriteString(ev.Output)
	case goActionPass, goActionFail, goActionSkip:
		c.result.Status = goTerminalStatus[ev.Action]
		c.result.DurationMs = eventDurationMs(ev, c.started)
		c.terminal = true
	}
}

// testCase finalizes the case: a test without a terminal event did not
// complete, and every non-passing case carries its captured output.
func (c *goCaseRun) testCase() model.TestCase {
	tc := c.result
	if !c.terminal {
		tc.Status = model.StatusError
		tc.Message = "test did not complete"
	}
	if tc.Status != model.StatusPassed {
		tc.Detail = strings.TrimSpace(c.output.String())
		if tc.Message == "" {
			tc.Message = firstLine(tc.Detail)
		}
	}
	return tc
}

func hasFailingCase(cases []model.TestCase) bool {
	for _, c := range cases {
		if c.Status == model.StatusFailed || c.Status == model.StatusError {
			return true
		}
	}
	return false
}

func eventDurationMs(event goTestEvent, started time.Time) float64 {
	if event.Elapsed > 0 {
		return event.Elapsed * msPerSecond
	}
	if !started.IsZero() && !event.Time.IsZero() && event.Time.After(started) {
		return float64(event.Time.Sub(started).Microseconds()) / 1000
	}
	return 0
}

// firstDiagnosticLine returns the first compiler message, skipping the
// "# import/path" banner lines the go command prints ahead of them.
func firstDiagnosticLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}

func firstLine(s string) string {
	if before, _, ok := strings.Cut(s, "\n"); ok {
		return strings.TrimSpace(before)
	}
	return strings.TrimSpace(s)
}
