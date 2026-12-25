package runner

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// alignCoveragePaths rewrites coverage paths to be repository-relative when
// that can be verified on disk, so reports, heatmaps, and changed-line analysis
// agree on one spelling. Two cases are handled: absolute paths beneath root,
// and (Cobertura) filenames relative to a <source> directory beneath root, as
// coverage.py emits for `--cov=<package>`. Paths that cannot be verified, such
// as artifacts produced on another machine, are left untouched.
func alignCoveragePaths(files []model.FileCoverage, sourceRoots []string, root string) {
	if root == "" || len(files) == 0 {
		return
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(rootAbs); err == nil {
		rootAbs = resolved
	}
	repo := repoRoot(rootAbs)
	for i := range files {
		files[i].Path = repo.align(files[i].Path, sourceRoots)
	}
}

// repoRoot is the resolved absolute project root that coverage paths are
// verified against.
type repoRoot string

// align returns the repository-relative spelling of one coverage path, or the
// path unchanged when no candidate location can be verified on disk.
func (r repoRoot) align(coveragePath string, sourceRoots []string) string {
	native := filepath.FromSlash(coveragePath)
	if filepath.IsAbs(native) {
		if rel, ok := r.relative(native); ok {
			return rel
		}
		return coveragePath
	}
	if _, ok := r.relative(filepath.Join(string(r), native)); ok {
		return coveragePath // already repository-relative
	}
	for _, source := range sourceRoots {
		base := filepath.FromSlash(source)
		if !filepath.IsAbs(base) {
			base = filepath.Join(string(r), base)
		}
		if rel, ok := r.relative(filepath.Join(base, native)); ok {
			return path.Clean(rel)
		}
	}
	return coveragePath
}

// relative returns candidate as a slash-separated path beneath the root. It
// succeeds only for an existing regular file that, after resolving symlinks,
// still lies inside the root.
func (r repoRoot) relative(candidate string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	rel, err := filepath.Rel(string(r), resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
