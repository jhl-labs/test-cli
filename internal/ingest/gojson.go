package ingest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jhl-labs/test-cli/internal/model"
)

// goTestEvent is one line of `go test -json` (test2json) output.
type goTestEvent struct {
	Time    time.Time `json:"Time"`
	Action  string    `json:"Action"`
	Package string    `json:"Package"`
	Test    string    `json:"Test"`
	Elapsed float64   `json:"Elapsed"`
	Output  string    `json:"Output"`
	// ImportPath and FailedBuild carry compiler diagnostics (Go 1.24+): build
	// output is reported against an import path rather than a package, and the
	// package's terminal "fail" event names the build that broke it.
	ImportPath  string `json:"ImportPath"`
	FailedBuild string `json:"FailedBuild"`
}

// looksLikeGoJSON reports whether data is a stream of go test -json events.
func looksLikeGoJSON(data []byte) bool {
	// Tolerate a few leading non-JSON lines (toolchain download notices or
	// wrapper banners) ahead of the first event.
	head := data[:min(len(data), 4096)]
	for i, line := range bytes.Split(head, []byte{'\n'}) {
		if i >= 20 {
			break
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		return bytes.Contains(line[:min(len(line), 400)], []byte(`"Action"`))
	}
	return false
}

// Actions of `go test -json` events that the parser reacts to.
const (
	goActionRun         = "run"
	goActionOutput      = "output"
	goActionPass        = "pass"
	goActionFail        = "fail"
	goActionSkip        = "skip"
	goActionBuildOutput = "build-output"
)

// goTerminalStatus maps the actions that end a test to its normalized status.
var goTerminalStatus = map[string]string{
	goActionPass: model.StatusPassed,
	goActionFail: model.StatusFailed,
	goActionSkip: model.StatusSkipped,
}

// ParseGoJSON converts `go test -json` output into normalized suites, one suite
// per package. Sub-test output is captured as the failing case's detail.
func ParseGoJSON(data []byte) ([]model.TestSuite, error) {
	stream := goTestStream{packages: map[string]*goPackageRun{}, buildOutput: map[string]*strings.Builder{}}
	sc := newLineScanner(data)
	for sc.Scan() {
		stream.consumeLine(sc.Bytes())
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if stream.malformed > 0 {
		return nil, fmt.Errorf("go test JSON contains %d malformed event(s)", stream.malformed)
	}
	return stream.suites(), nil
}

// goTestStream accumulates the events of one `go test -json` stream.
type goTestStream struct {
	packages    map[string]*goPackageRun
	pkgOrder    []string                    // packages in first-seen order
	buildOutput map[string]*strings.Builder // import path -> compiler output
	malformed   int
}

// consumeLine folds one raw output line into the stream, skipping the
// non-event lines (toolchain notices, blank lines) wrappers may interleave.
func (s *goTestStream) consumeLine(raw []byte) {
	line := bytes.TrimSpace(raw)
	if len(line) == 0 || line[0] != '{' {
		return
	}
	var ev goTestEvent
	if err := json.Unmarshal(line, &ev); err != nil {
		s.malformed++
		return
	}
	switch {
	case ev.Package == "":
		s.recordBuildOutput(ev)
	case ev.Test == "":
		s.packageRun(ev.Package).recordPackageEvent(ev)
	default:
		s.packageRun(ev.Package).caseRun(ev.Package, ev.Test).recordEvent(ev)
	}
}

// recordBuildOutput keeps compiler output, which is reported against an import
// path instead of a package. Other package-less events carry no evidence.
func (s *goTestStream) recordBuildOutput(ev goTestEvent) {
	if ev.ImportPath == "" || ev.Action != goActionBuildOutput {
		return
	}
	if s.buildOutput[ev.ImportPath] == nil {
		s.buildOutput[ev.ImportPath] = &strings.Builder{}
	}
	s.buildOutput[ev.ImportPath].WriteString(ev.Output)
}

func (s *goTestStream) packageRun(pkg string) *goPackageRun {
	run := s.packages[pkg]
	if run == nil {
		run = &goPackageRun{cases: map[string]*goCaseRun{}}
		s.packages[pkg] = run
		s.pkgOrder = append(s.pkgOrder, pkg)
	}
	return run
}

// compilerOutput returns the trimmed compiler diagnostics of a failed build,
// or "" when none were reported for that import path.
func (s *goTestStream) compilerOutput(importPath string) string {
	if out := s.buildOutput[importPath]; out != nil {
		return strings.TrimSpace(out.String())
	}
	return ""
}

// suites renders the accumulated packages, omitting those without any case.
func (s *goTestStream) suites() []model.TestSuite {
	var suites []model.TestSuite
	for _, pkg := range s.pkgOrder {
		run := s.packages[pkg]
		suite := model.TestSuite{Name: pkg, Language: "go", Cases: run.testCases()}
		if run.failed && !hasFailingCase(suite.Cases) {
			suite.Cases = append(suite.Cases, run.processFailure(pkg, s.compilerOutput(run.failedBuild)))
		}
		if len(suite.Cases) > 0 {
			suites = append(suites, suite)
		}
	}
	return suites
}
