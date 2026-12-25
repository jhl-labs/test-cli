package lang

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// globMatch checks a glob in the root directory and one level of subdirectories
// (covers e.g. a *.csproj nested under src/).
func globMatch(root, pattern string) bool {
	if m, _ := filepath.Glob(filepath.Join(root, pattern)); len(m) > 0 {
		return true
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if m, _ := filepath.Glob(filepath.Join(root, e.Name(), pattern)); len(m) > 0 {
			return true
		}
	}
	return false
}

// FindArtifacts resolves globs from the fresh raw output directory first. The
// project root is only used as a fallback, which prevents stale root artifacts
// from being combined with the current run. Excluded directories (normally the
// rendered report output) are never considered during root fallback scans.
func FindArtifacts(globs []string, out, root string, excluded ...string) []string {
	if matches := findArtifactsIn(globs, out); len(matches) > 0 {
		return matches
	}
	return findArtifactsIn(globs, root, excluded...)
}

func findArtifactsIn(globs []string, base string, excluded ...string) []string {
	set := map[string]struct{}{}
	for _, g := range globs {
		for _, m := range globCandidates(base, g, excluded) {
			if isProjectArtifact(m, base, excluded) {
				set[m] = struct{}{}
			}
		}
	}
	out2 := make([]string, 0, len(set))
	for k := range set {
		out2 = append(out2, k)
	}
	sort.Strings(out2)
	return out2
}

// globCandidates expands one artifact glob beneath base.
func globCandidates(base, glob string, excluded []string) []string {
	if strings.Contains(glob, "**") {
		return recursiveGlob(base, glob, excluded...)
	}
	matches, _ := filepath.Glob(filepath.Join(base, glob))
	return matches
}

// isProjectArtifact accepts only regular files that stay inside base once
// symlinks are resolved. Artifact discovery must not follow
// repository-controlled symlinks to files outside the analyzed project.
// Explicit --tests/--coverage paths remain available when a caller
// intentionally trusts such a path.
func isProjectArtifact(candidate, base string, excluded []string) bool {
	fi, err := os.Lstat(candidate)
	return err == nil && fi.Mode().IsRegular() && pathResolvedWithin(candidate, base) && !pathExcluded(candidate, excluded)
}

// recursiveGlob matches a "**"-containing pattern by walking base and testing
// each file's full base-relative path. A doublestar consumes zero or more path
// segments; ordinary segments retain filepath.Match semantics.
func recursiveGlob(base, pattern string, excluded ...string) []string {
	pattern = strings.TrimPrefix(filepath.ToSlash(pattern), "./")
	var matches []string
	_ = filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != base && skipArtifactDir(path, d.Name(), excluded) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(base, path)
		if relErr == nil && doublestarMatch(pattern, filepath.ToSlash(rel)) {
			matches = append(matches, path)
		}
		return nil
	})
	return matches
}

// skipArtifactDir reports whether a recursive scan should not descend into
// dir: excluded report output, or a directory that never holds current
// artifacts (VCS metadata, dependencies, caches).
func skipArtifactDir(dir, name string, excluded []string) bool {
	return pathExcluded(dir, excluded) || artifactIgnoredDir(name)
}

func doublestarMatch(pattern, value string) bool {
	patterns := strings.Split(strings.Trim(pattern, "/"), "/")
	values := strings.Split(strings.Trim(value, "/"), "/")
	type state struct{ pattern, value int }
	seen := map[state]bool{}
	var match func(int, int) bool
	match = func(pi, vi int) bool {
		if pi == len(patterns) {
			return vi == len(values)
		}
		key := state{pi, vi}
		if seen[key] {
			return false
		}
		seen[key] = true
		if patterns[pi] == "**" {
			return match(pi+1, vi) || (vi < len(values) && match(pi, vi+1))
		}
		if vi >= len(values) {
			return false
		}
		matched, err := filepath.Match(patterns[pi], values[vi])
		return err == nil && matched && match(pi+1, vi+1)
	}
	return match(0, 0)
}

func artifactIgnoredDir(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".hg", ".svn", "node_modules", "vendor", "reports", "dist", "out", ".venv", "venv", ".tox", ".pytest_cache", ".mypy_cache":
		return true
	default:
		return false
	}
}

// pathExcluded reports whether path lies in (or is) one of the excluded
// directories, comparing symlink-resolved locations.
func pathExcluded(path string, excluded []string) bool {
	abs, err := resolvedPath(path)
	if err != nil {
		return false
	}
	for _, dir := range excluded {
		if dir == "" {
			continue
		}
		ex, err := resolvedPath(dir)
		if err == nil && isWithin(ex, abs) {
			return true
		}
	}
	return false
}

// pathResolvedWithin reports whether path, after resolving symlinks, lies in
// (or is) base.
func pathResolvedWithin(path, base string) bool {
	resolvedBase, err := resolvedPath(base)
	if err != nil {
		return false
	}
	resolvedCandidate, err := resolvedPath(path)
	if err != nil {
		return false
	}
	return isWithin(resolvedBase, resolvedCandidate)
}

// isWithin reports whether target is dir or lies beneath it. Both must already
// be absolute and symlink-resolved.
func isWithin(dir, target string) bool {
	rel, err := filepath.Rel(dir, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func resolvedPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
