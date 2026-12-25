package analysis

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// GitChangedLines returns added/modified line numbers by repository-relative
// path. It intentionally excludes deleted lines because they cannot require
// coverage in the current source tree.
func GitChangedLines(root, base string) (map[string][]int, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return nil, fmt.Errorf("empty Git diff base")
	}
	resolved, err := gitOutput(root, "rev-parse", "--verify", "--end-of-options", base+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("resolve Git base %q: %w", base, err)
	}
	commit := strings.TrimSpace(string(resolved))
	if mergeBase, mergeErr := gitOutput(root, "merge-base", commit, "HEAD"); mergeErr == nil && strings.TrimSpace(string(mergeBase)) != "" {
		commit = strings.TrimSpace(string(mergeBase))
	}
	patch, err := gitWorktreeOutput(root, "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", "--unified=0", "--diff-filter=ACMR", "--relative", commit, "--", ".")
	if err != nil {
		return nil, fmt.Errorf("git diff from %q: %w", base, err)
	}
	changed := parseGitPatch(patch)
	if err := addUntrackedFiles(root, changed); err != nil {
		return nil, err
	}
	return changed, nil
}

// addUntrackedFiles records every untracked, non-ignored file under root as
// changed. Tracked changes already present in changed win.
func addUntrackedFiles(root string, changed map[string][]int) error {
	untracked, err := gitOutput(root, "-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z", "--", ".")
	if err != nil {
		return fmt.Errorf("list untracked files: %w", err)
	}
	for _, rawPath := range bytes.Split(untracked, []byte{0}) {
		path := normalizedChangePath(string(rawPath))
		if path == "" || ignoredChangePath(path) {
			continue
		}
		if _, tracked := changed[path]; tracked {
			continue
		}
		lines, err := untrackedFileLines(root, path)
		if err != nil {
			return err
		}
		changed[path] = lines
	}
	return nil
}

// untrackedFileLines returns the changed line numbers of one untracked file:
// every line of a regular production source file, and a single presence marker
// for anything else.
func untrackedFileLines(root, path string) ([]int, error) {
	presenceOnly := []int{1}
	language := sourceLanguage(path)
	if language == "" || isTestFile(path, language) {
		// Only file presence is needed for non-production files; their line
		// count never enters changed-code coverage.
		return presenceOnly, nil
	}
	candidate := filepath.Join(root, filepath.FromSlash(path))
	info, statErr := os.Lstat(candidate)
	if statErr != nil {
		return nil, fmt.Errorf("inspect untracked source %s: %w", path, statErr)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		// Treat the link itself as changed evidence without following it. A
		// repository must not make analysis read an arbitrary external target.
		return presenceOnly, nil
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("untracked source %s is not a regular file", path)
	}
	lineCount, readErr := fileLineCount(candidate)
	if readErr != nil {
		return nil, fmt.Errorf("read untracked source %s: %w", path, readErr)
	}
	lines := make([]int, lineCount)
	for i := range lines {
		lines[i] = i + 1
	}
	return lines, nil
}

func fileLineCount(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	buf := make([]byte, 64*1024)
	count := 0
	hasData := false
	last := byte('\n')
	for {
		n, readErr := f.Read(buf)
		if n > 0 {
			hasData = true
			count += bytes.Count(buf[:n], []byte{'\n'})
			last = buf[n-1]
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return 0, readErr
		}
	}
	if hasData && last != '\n' {
		count++
	}
	return count, nil
}

func parseGitPatch(patch []byte) map[string][]int {
	lineSets := map[string]map[int]bool{}
	current := ""
	for _, raw := range strings.Split(strings.ReplaceAll(string(patch), "\r\n", "\n"), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if strings.HasPrefix(line, "+++ ") {
			current = patchPath(strings.TrimPrefix(line, "+++ "))
			if current != "" && lineSets[current] == nil {
				lineSets[current] = map[int]bool{}
			}
			continue
		}
		if current == "" {
			continue
		}
		start, count, ok := hunkAddedRange(line)
		for n := start; ok && n < start+count; n++ {
			lineSets[current][n] = true
		}
	}
	out := make(map[string][]int, len(lineSets))
	for path, set := range lineSets {
		out[path] = sortedKeys(set)
	}
	return out
}

// hunkAddedRange extracts the new-file line range from a unified diff hunk
// header ("@@ -a,b +c,d @@"); ok is false for any other line.
func hunkAddedRange(line string) (start, count int, ok bool) {
	if !strings.HasPrefix(line, "@@ ") {
		return 0, 0, false
	}
	fields := strings.Fields(line)
	if len(fields) < 3 || !strings.HasPrefix(fields[2], "+") {
		return 0, 0, false
	}
	return parseHunkRange(strings.TrimPrefix(fields[2], "+"))
}

func patchPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(value, "\"") {
		if unquoted, err := strconv.Unquote(value); err == nil {
			value = unquoted
		}
	}
	value = strings.TrimPrefix(value, "b/")
	return normalizedChangePath(value)
}

func parseHunkRange(value string) (start, count int, ok bool) {
	parts := strings.SplitN(value, ",", 2)
	start, err := strconv.Atoi(parts[0])
	if err != nil || start <= 0 {
		return 0, 0, false
	}
	count = 1
	if len(parts) == 2 {
		count, err = strconv.Atoi(parts[1])
		if err != nil || count < 0 {
			return 0, 0, false
		}
	}
	return start, count, true
}
