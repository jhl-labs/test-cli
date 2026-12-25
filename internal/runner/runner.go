// Package runner orchestrates a full test+coverage run: it detects languages,
// invokes each language's test command, locates the native artifacts they
// produce, and ingests them into a single normalized model.Report. It is the
// glue between lang (what to run), ingest (how to parse), and report (how to
// render).
package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jhl-labs/test-cli/internal/analysis"
	"github.com/jhl-labs/test-cli/internal/config"
	"github.com/jhl-labs/test-cli/internal/lang"
	"github.com/jhl-labs/test-cli/internal/model"
)

// Options controls a run.
type Options struct {
	Root        string        // project root (working directory for commands)
	OutDir      string        // report output directory
	ToolVersion string        // embedded into the report
	Languages   []string      // restrict to these languages (empty = all detected)
	Config      config.Config // project configuration (command overrides etc.)
	NoRun       bool          // skip command execution; only ingest existing artifacts
	SkipDetect  bool          // skip language detection/scanning (pure ingest mode)
	Timeout     time.Duration // per-command timeout (0 = none)
	Log         io.Writer     // progress log (may be nil)
	// IngestTests / IngestCoverage ingest explicit artifact files instead of (or
	// in addition to) discovered ones. Used by the `ingest` command.
	IngestTests    []string
	IngestCoverage []string
}

// pipeline carries the state of one Run: the report being assembled and the
// bookkeeping shared by the explicit-ingest and per-adapter stages.
type pipeline struct {
	opts    Options
	report  *model.Report
	rawRoot string
	// langSet records every language that contributed evidence.
	langSet map[string]bool
	// withoutTests lists executed languages that produced no current test cases.
	withoutTests []string
}

func newPipeline(opts Options) *pipeline {
	return &pipeline{
		opts: opts,
		report: &model.Report{
			Schema:      model.SchemaID,
			ToolVersion: opts.ToolVersion,
			GeneratedAt: time.Now(),
			Root:        opts.Root,
		},
		rawRoot: filepath.Join(opts.OutDir, "raw"),
		langSet: map[string]bool{},
	}
}

// logf writes one progress line when a log writer is configured.
func (p *pipeline) logf(format string, a ...any) {
	if p.opts.Log != nil {
		fmt.Fprintf(p.opts.Log, format+"\n", a...)
	}
}

// Run executes the pipeline and returns a finalized, normalized report.
func Run(ctx context.Context, opts Options) (*model.Report, error) {
	p := newPipeline(opts)

	// Provenance is recorded before any test command runs: it identifies the
	// tree the evidence was measured on, not what the test run left behind.
	// Ingest and analyze runs record the root they are run in the same way.
	p.report.Source = analysis.GitSource(opts.Root, opts.OutDir)

	// Explicit ingest mode: parse provided artifacts and finish.
	if len(opts.IngestTests) > 0 || len(opts.IngestCoverage) > 0 {
		p.ingestExplicit()
	}
	if !opts.NoRun {
		// raw is entirely tool-owned. Clearing it once also removes artifacts for
		// languages selected in a previous run but not in this one.
		if err := os.RemoveAll(p.rawRoot); err != nil {
			return nil, fmt.Errorf("clear generated raw artifacts: %w", err)
		}
	}

	if err := p.runAdapters(ctx); err != nil {
		return nil, err
	}

	for l := range p.langSet {
		p.report.Languages = append(p.report.Languages, l)
	}
	p.report.Normalize()
	analysis.Evaluate(p.report, opts.Root)
	return p.report, nil
}

// runAdapters runs every selected language and fails when an executed
// language produced no current test cases.
func (p *pipeline) runAdapters(ctx context.Context) error {
	var adapters []*lang.Adapter
	if !p.opts.SkipDetect {
		adapters = selectAdapters(p.opts)
	}
	for _, a := range adapters {
		if err := p.runAdapter(ctx, a); err != nil {
			return err
		}
	}
	if len(p.withoutTests) > 0 {
		return fmt.Errorf("no current test cases were produced for: %s", strings.Join(p.withoutTests, ", "))
	}
	return nil
}

// runAdapter runs one language end to end: execute its commands (unless
// NoRun), locate the artifacts they produced, and ingest them.
func (p *pipeline) runAdapter(ctx context.Context, a *lang.Adapter) error {
	if err := ctx.Err(); err != nil && !p.opts.NoRun {
		return fmt.Errorf("run interrupted: %w", err)
	}
	rawDir := filepath.Join(p.rawRoot, a.Name)
	if err := os.MkdirAll(rawDir, 0o755); err != nil {
		return err
	}
	if err := prepareAdapterRuntime(a, rawDir); err != nil {
		return err
	}
	found, err := p.produceArtifacts(ctx, a, rawDir)
	if err != nil {
		return err
	}
	if len(found.tests) == 0 && len(found.coverage) == 0 {
		p.logf("  %s: no artifacts found", a.Name)
		if !p.opts.NoRun {
			p.withoutTests = append(p.withoutTests, a.Name)
		}
		return nil
	}
	p.ingestAdapterTests(a.Name, found)
	p.ingestAdapterCoverage(a.Name, found.coverage)
	return nil
}

func prepareAdapterRuntime(adapter *lang.Adapter, rawDir string) error {
	if adapter == nil || adapter.Name != "rust" {
		return nil
	}
	junitPath := filepath.Join(rawDir, "junit.xml")
	configPath := filepath.Join(rawDir, "nextest.toml")
	content := fmt.Sprintf("[profile.default.junit]\npath = %q\n", junitPath)
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write Rust nextest tool config: %w", err)
	}
	return nil
}

func reportOutputExclusion(root, outDir string) string {
	r, rerr := filepath.Abs(root)
	o, oerr := filepath.Abs(outDir)
	if rerr != nil || oerr != nil || r == o {
		return ""
	}
	return o
}

func selectAdapters(opts Options) []*lang.Adapter {
	filter := opts.Languages
	if len(filter) == 0 {
		filter = opts.Config.Languages
	}
	if len(filter) > 0 {
		var out []*lang.Adapter
		seen := map[string]bool{}
		for _, name := range filter {
			if a := lang.Get(name); a != nil && !seen[a.Name] {
				seen[a.Name] = true
				out = append(out, a)
			}
		}
		return out
	}
	return lang.Detect(opts.Root)
}
