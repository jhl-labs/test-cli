package analysis

import (
	"bytes"
	"fmt"
	"go/build"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// coverageExpected suppresses missing-evidence findings for declaration-only
// Go/Rust files that their native coverage tools correctly omit because they
// contain no executable function body. Other languages remain conservative.
func coverageExpected(root, path, language string) bool {
	if root == "" || (language != langGo && language != langRust) {
		return true
	}
	data, err := readSourceWithinRoot(root, normalizedChangePath(path))
	if err != nil {
		return true
	}
	if language == langGo && goFileExcludedFromBuild(path, data) {
		return false
	}
	return hasExecutableFunction(data, language)
}

// hasExecutableFunction scans Go or Rust source, outside comments, for a
// function the native coverage tool would instrument.
func hasExecutableFunction(data []byte, language string) bool {
	inBlockComment := false
	for _, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line, ok := codeAfterBlockComment(strings.TrimSpace(raw), &inBlockComment)
		if ok && !strings.HasPrefix(line, "//") && declaresFunction(line, language) {
			return true
		}
	}
	return false
}

// codeAfterBlockComment returns what remains of a trimmed line once a block
// comment open at its start (carried over or begun here) is removed. ok is
// false when the comment swallows the rest of the line.
func codeAfterBlockComment(line string, inBlockComment *bool) (string, bool) {
	if *inBlockComment {
		end := strings.Index(line, "*/")
		if end < 0 {
			return "", false
		}
		line = strings.TrimSpace(line[end+2:])
		*inBlockComment = false
	}
	if strings.HasPrefix(line, "/*") {
		end := strings.Index(line[2:], "*/")
		if end < 0 {
			*inBlockComment = true
			return "", false
		}
		line = strings.TrimSpace(line[end+4:])
	}
	return line, true
}

// declaresFunction reports whether a Go or Rust code line starts or contains a
// function with a body the native coverage tool would instrument.
func declaresFunction(line, language string) bool {
	if language == langGo {
		return strings.HasPrefix(line, "func ") || strings.Contains(line, "func(")
	}
	return strings.HasPrefix(line, "fn ") || strings.Contains(line, " fn ")
}

// goFileExcludedFromBuild reports whether a Go file is compiled out on the
// platform running the analysis, by filename suffix (_windows.go) or //go:build
// constraint. The coverage profile was produced by this toolchain, so such a
// file is legitimately absent from it rather than missing evidence.
func goFileExcludedFromBuild(path string, data []byte) bool {
	ctxt := build.Default
	ctxt.OpenFile = func(string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	match, err := ctxt.MatchFile(filepath.Dir(path), filepath.Base(path))
	return err == nil && !match
}

func readSourceWithinRoot(root, relative string) ([]byte, error) {
	resolved, err := resolveWithinRoot(root, relative)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSourceBytes {
		return nil, fmt.Errorf("source path is not a readable project file")
	}
	return os.ReadFile(resolved)
}

// resolveWithinRoot resolves symlinks in root/relative and rejects a result
// outside the (resolved) root.
func resolveWithinRoot(root, relative string) (string, error) {
	rootResolved, err := resolvedAbs(root)
	if err != nil {
		return "", err
	}
	resolved, err := resolvedAbs(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(rootResolved, resolved)
	if err != nil || escapesParent(rel) {
		return "", fmt.Errorf("source path escapes repository root")
	}
	return resolved, nil
}

// resolvedAbs returns the absolute, symlink-free form of an existing path.
func resolvedAbs(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// escapesParent reports whether a relative path climbs out of its base.
func escapesParent(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
