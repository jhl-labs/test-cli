package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jhl-labs/test-cli/internal/config"
	"github.com/jhl-labs/test-cli/internal/lang"
)

// projectCommand describes a command of the form
// "<name> [target] [--<switch>]" that inspects a project without running it.
type projectCommand struct {
	name        string
	switchName  string
	switchUsage string
	// inspect implements the command once the project is loaded.
	inspect func(p projectInvocation) int
}

// projectInvocation is a parsed projectCommand line and its loaded project.
type projectInvocation struct {
	root string
	cfg  config.Config
	// enabled is the value of the command's boolean switch.
	enabled bool
	stdout  io.Writer
	stderr  io.Writer
}

// run parses the command line (target defaults to the current directory),
// loads the targeted project, and hands it to inspect. Parse and load problems
// are reported on stderr and returned as a non-OK exit code.
func (c projectCommand) run(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(c.name, stderr)
	enabled := fs.Bool(c.switchName, false, c.switchUsage)
	target, err := parseWithTarget(fs, args, ".")
	if err != nil {
		return ExitUsage
	}
	root, cfg, code := loadProject(target, stderr)
	if code != ExitOK {
		return code
	}
	return c.inspect(projectInvocation{root: root, cfg: cfg, enabled: *enabled, stdout: stdout, stderr: stderr})
}

// loadProject resolves the target directory and loads its project config. On
// failure it reports the problem on stderr and returns a non-OK exit code.
func loadProject(target string, stderr io.Writer) (root string, cfg config.Config, code int) {
	root, err := filepath.Abs(target)
	if err != nil {
		return "", cfg, usageError(stderr, err)
	}
	if !isDir(root) {
		return "", cfg, usageError(stderr, fmt.Errorf("target is not a readable directory: %s", root))
	}
	cfg, err = config.Load(root)
	if err != nil {
		return "", cfg, runFailure(stderr, err)
	}
	return root, cfg, ExitOK
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// languageInUse reports whether a language applies to the project: detected on
// disk, selected in the config, or given a command override.
func languageInUse(a *lang.Adapter, root string, cfg config.Config) bool {
	return a.Present(root) || containsString(cfg.Languages, a.Name) || len(cfg.Commands[a.Name]) > 0
}
