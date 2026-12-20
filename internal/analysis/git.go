package analysis

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jhl-labs/test-cli/internal/model"
)

// GitTimeout bounds one git invocation. Every query is local and read-only, so
// a healthy repository answers well within it; a hung git must not hang a run.
var GitTimeout = 60 * time.Second

// gitHardening is prepended to every invocation. The analyzed checkout is
// untrusted input: command-line configuration overrides the repository's own
// config, so its .git/config cannot make test-cli execute a program through
// core.fsmonitor, a hooks directory, or a pager.
var gitHardening = []string{
	"--no-pager",
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.pager=cat",
}

// gitOutput runs one hardened, read-only git query in root and returns its
// standard output only.
func gitOutput(root string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), GitTimeout)
	defer cancel()
	full := append(append([]string{}, gitHardening...), args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_PAGER=cat",
	)
	// A child that inherited the pipes must not keep Wait blocked after the
	// deadline kills git itself.
	cmd.WaitDelay = 2 * time.Second
	// Keep stderr out of the parsed result: warnings (CRLF conversion, safe
	// directory hints) must not be mistaken for commits, paths, or patch text.
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("git timed out after %s", GitTimeout)
	}
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return nil, fmt.Errorf("%w: %s", err, detail)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

// gitWorktreeOutput is gitOutput for queries that compare working-tree file
// content with the index (status, diff). Those run the clean/process filter a
// path's attributes select, and the filter command comes from configuration.
// Drivers defined by the repository itself are therefore switched off on the
// command line; drivers from the user's own global or system configuration
// (Git LFS, typically) are trusted and left alone.
func gitWorktreeOutput(root string, args ...string) ([]byte, error) {
	overrides, err := repoFilterOverrides(root)
	if err != nil {
		return nil, err
	}
	return gitOutput(root, append(overrides, args...)...)
}

// repoFilterOverrides returns the -c arguments that neutralize every filter
// driver configured in repository-local (or per-worktree) configuration.
func repoFilterOverrides(root string) ([]string, error) {
	out, err := gitOutput(root, "config", "--show-scope", "--includes", "--name-only", "-z", "--get-regexp", `^filter\..*\.(clean|smudge|process)$`)
	if err != nil {
		// Exit status 1 means "no such key": nothing to neutralize. Anything
		// else (not a repository, unreadable config) fails the real query too.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil, nil
		}
		return nil, err
	}
	fields := strings.Split(string(out), "\x00")
	seen := map[string]bool{}
	var overrides []string
	for i := 0; i+1 < len(fields); i += 2 {
		scope, key := fields[i], fields[i+1]
		if scope != "local" && scope != "worktree" {
			continue
		}
		dot := strings.LastIndexByte(key, '.')
		if dot <= len("filter.") {
			continue
		}
		driver := key[:dot] // "filter.<name>", name kept verbatim
		if seen[driver] {
			continue
		}
		seen[driver] = true
		overrides = append(overrides,
			"-c", driver+".clean=",
			"-c", driver+".smudge=",
			"-c", driver+".process=",
			"-c", driver+".required=false",
		)
	}
	return overrides, nil
}

// GitSource identifies the source revision the report was produced from: the
// HEAD commit of the Git work tree containing root, and whether that work tree
// has uncommitted changes. outDir, the tool's own output directory, is left
// out of the dirty check so a report written inside the repository does not
// mark every later run dirty.
//
// It returns nil when root is not inside a Git work tree, HEAD does not name a
// commit, or git cannot be run: provenance is then unknown, and an unknown
// source is never reported as a guessed or empty one.
func GitSource(root, outDir string) *model.Source {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	top, err := gitOutput(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	toplevel := strings.TrimRight(string(top), "\r\n")
	if toplevel == "" {
		return nil
	}
	head, err := gitOutput(root, "rev-parse", "--verify", "--end-of-options", "HEAD^{commit}")
	if err != nil {
		return nil
	}
	commit := strings.TrimSpace(string(head))
	if !isFullSHA1(commit) {
		return nil
	}
	// --ignore-submodules=all: a submodule carries its own configuration
	// (including filter drivers), which must not be consulted.
	args := []string{"status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=all", "-z", "--", ":(top)"}
	if rel, ok := pathBelow(filepath.FromSlash(toplevel), outDir); ok {
		args = append(args, ":(top,exclude,literal)"+rel)
	}
	status, err := gitWorktreeOutput(root, args...)
	if err != nil {
		return nil
	}
	return &model.Source{Commit: commit, Dirty: len(status) > 0}
}

func isFullSHA1(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// pathBelow returns target as a slash-separated path relative to dir when
// target lies strictly inside dir. Symlinks are resolved first (the output
// directory may not exist yet, so its deepest existing ancestor is resolved)
// because git reports the physical top-level path.
func pathBelow(dir, target string) (string, bool) {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(target) == "" {
		return "", false
	}
	dirAbs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(resolveExisting(dirAbs), resolveExisting(targetAbs))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// resolveExisting resolves symlinks in the longest existing prefix of path and
// re-appends the part that does not exist yet.
func resolveExisting(path string) string {
	rest := ""
	current := path
	for {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		rest = filepath.Join(filepath.Base(current), rest)
		current = parent
	}
}
