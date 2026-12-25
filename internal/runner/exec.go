package runner

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jhl-labs/test-cli/internal/lang"
)

const (
	// logTailBytes bounds how much command output is echoed to the progress log.
	logTailBytes = 4000
	// failureDetailBytes bounds the output tail quoted in a failure reason.
	failureDetailBytes = 500
)

// commandWaitDelay bounds how long a finished or killed command may keep its
// output pipes open through orphaned child processes. It is a variable only so
// tests can shorten it.
var commandWaitDelay = 10 * time.Second

// commandsFor returns the adapter's commands for this project, replaced by the
// per-language override from the project config when one is set.
func (p *pipeline) commandsFor(a *lang.Adapter) []lang.Command {
	override, ok := p.opts.Config.Commands[a.Name]
	if !ok || len(override) == 0 {
		return a.CommandsFor(p.opts.Root)
	}
	var commands []lang.Command
	for _, argv := range override {
		commands = append(commands, lang.Command{Args: argv})
	}
	return commands
}

// runCommands executes the adapter's test commands in order and returns a
// description of each one that exited unsuccessfully. Failures do not stop the
// sequence: whatever artifacts were produced are still ingested.
func (p *pipeline) runCommands(ctx context.Context, a *lang.Adapter, rawDir string) []string {
	var failures []string
	for _, cmd := range p.commandsFor(a) {
		args := cmd.Render(rawDir, p.opts.Root)
		if len(args) == 0 {
			continue
		}
		p.logf("  %s: $ %s", a.Name, shellJoin(args))

		if ctx.Err() != nil {
			break
		}
		result := p.runCommand(ctx, args, cmd.Stdout, rawDir)
		if ctx.Err() != nil {
			break // interrupted: Run reports it; the exit status is noise
		}
		if result.err != nil {
			failures = append(failures, p.describeFailure(a.Name, result))
		}
	}
	return failures
}

// commandResult is the outcome of one executed command. output holds the
// diagnostic stream: combined output, or stderr when stdout is the artifact.
type commandResult struct {
	output   []byte
	err      error
	timedOut bool
}

// runCommand executes one rendered command under the configured timeout.
func (p *pipeline) runCommand(ctx context.Context, args []string, stdoutName, rawDir string) commandResult {
	cctx, cancel := ctx, context.CancelFunc(func() {})
	if p.opts.Timeout > 0 {
		cctx, cancel = context.WithTimeout(ctx, p.opts.Timeout)
	}
	defer cancel()
	c := newCommand(cctx, args, p.opts.Root, rawDir)

	var result commandResult
	if stdoutName != "" {
		result.output, result.err = runCapturingStdout(c, filepath.Join(rawDir, stdoutName))
	} else {
		result.output, result.err = c.CombinedOutput()
		if len(result.output) > 0 && p.opts.Log != nil {
			// Echo a trimmed tail so CI logs show test framework output.
			p.opts.Log.Write(trimTail(result.output, logTailBytes))
		}
	}
	result.timedOut = p.opts.Timeout > 0 && cctx.Err() == context.DeadlineExceeded && ctx.Err() == nil
	return result
}

// newCommand builds the process for one test command, rooted at the project
// and isolated so cancellation reaches its whole process tree.
func newCommand(ctx context.Context, args []string, root, rawDir string) *exec.Cmd {
	c := exec.CommandContext(ctx, args[0], args[1:]...)
	c.Dir = root
	c.Env = os.Environ()
	// jest-junit honors JEST_JUNIT_OUTPUT_DIR/FILE.
	c.Env = append(c.Env, "JEST_JUNIT_OUTPUT_DIR="+rawDir, "JEST_JUNIT_OUTPUT_FILE="+filepath.Join(rawDir, "junit.xml"))
	// A descendant that escapes the process group (or any child on platforms
	// without one) can keep the output pipes open; without a bound, Wait
	// would block on it long after the timeout fired.
	c.WaitDelay = commandWaitDelay
	isolateProcessGroup(c)
	return c
}

// runCapturingStdout runs c with its standard output redirected to the
// artifact file at path and returns what it wrote to stderr. Stdout is the
// artifact; stderr is kept for diagnostics because some failures (bad flags,
// missing modules) are reported only there.
func runCapturingStdout(c *exec.Cmd, path string) ([]byte, error) {
	var stderr bytes.Buffer
	f, err := os.Create(path)
	if err != nil {
		return stderr.Bytes(), err
	}
	c.Stdout = f
	c.Stderr = &stderr
	err = c.Run()
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return stderr.Bytes(), err
}

// describeFailure logs an unsuccessful command and returns the reason recorded
// in the report: the exit error (or timeout) followed by a tail of its output.
func (p *pipeline) describeFailure(language string, result commandResult) string {
	reason := result.err.Error()
	if result.timedOut {
		reason = fmt.Sprintf("timed out after %s", p.opts.Timeout)
	}
	p.logf("  %s: command exited with error (%s) — continuing to ingest artifacts", language, reason)
	if detail := strings.TrimSpace(string(trimTail(result.output, failureDetailBytes))); detail != "" {
		reason += ": " + detail
	}
	return reason
}
