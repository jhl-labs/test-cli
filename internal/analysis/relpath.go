package analysis

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// assignRelPaths sets FileCoverage.RelPath to the root-relative path of each
// coverage file that can be tied to exactly one existing file under the root,
// and clears it otherwise. Coverage tools spell paths their own way (Go uses
// module import paths, JaCoCo package paths); consumers joining coverage with
// repository paths need the root-relative spelling. The order is:
//
//  1. the path already names a file under the root (relative or absolute);
//  2. Go, when a go.mod is found at, above, or below the root: the path starts
//     with that module's path and the remainder names a file in the module.
//     Nothing else is tried for a Go file once the modules are known;
//  3. otherwise exactly one scanned file matches by whole path components at
//     the end (the rule risk analysis has always used). Two candidates mean no
//     answer: attributing one file's coverage to another is worse than not
//     mapping it.
func assignRelPaths(files []model.FileCoverage, index projectIndex) {
	if index.rootAbs == "" {
		return
	}
	modules := goModules(index)
	for i := range files {
		files[i].RelPath = ""
		if cp := filepath.ToSlash(strings.TrimSpace(files[i].Path)); cp != "" {
			files[i].RelPath = relPathFor(cp, index, modules)
		}
	}
}

// relPathFor applies the mapping order documented on assignRelPaths to one
// slash-separated coverage path; "" means no unambiguous file.
func relPathFor(cp string, index projectIndex, modules []goModule) string {
	if filepath.IsAbs(filepath.FromSlash(cp)) {
		rel, _ := fileUnderRoot(index.rootAbs, filepath.FromSlash(cp))
		return rel
	}
	if rel, ok := fileUnderRoot(index.rootAbs, filepath.Join(index.rootAbs, filepath.FromSlash(cp))); ok {
		return rel
	}
	if strings.HasSuffix(cp, ".go") && len(modules) > 0 {
		// Go coverage names files by import path. With the modules known,
		// that is decisive: a path no module here owns belongs to another
		// module, and must not be matched to a same-named local file.
		rel, _ := goModuleRelPath(index.rootAbs, modules, cp)
		return rel
	}
	if i, ok := uniqueSuffixMatch(index.files, path.Clean(cp)); ok {
		return index.files[i]
	}
	return ""
}

// fileUnderRoot reports candidate as a slash-separated path relative to
// rootAbs when it resolves to a regular file inside it. Symlinks are resolved
// first so a link cannot present an outside file as part of the project.
func fileUnderRoot(rootAbs, candidate string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	rel, err := filepath.Rel(rootAbs, resolved)
	if err != nil || !strictlyBelow(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// strictlyBelow reports whether a filepath.Rel result names something inside
// its base directory, excluding the base itself.
func strictlyBelow(rel string) bool {
	return rel != "." && !escapesParent(rel) && !filepath.IsAbs(rel)
}

const maxGoModBytes = 1024 * 1024

type goModule struct {
	path string // module path, e.g. github.com/o/r
	dir  string // absolute directory holding go.mod
}

// goModules collects the Go modules that can own files under the root: the
// nearest go.mod at or above it, and every go.mod the project scan found below
// it. Longer module paths come first so a nested module wins over its parent.
func goModules(index projectIndex) []goModule {
	var modules []goModule
	seen := map[string]bool{}
	for _, rel := range index.goMods {
		dir := filepath.Join(index.rootAbs, filepath.FromSlash(rel))
		if seen[dir] {
			continue
		}
		seen[dir] = true
		if module, ok := readGoModule(dir); ok {
			modules = append(modules, module)
		}
	}
	if !seen[index.rootAbs] {
		if module, ok := nearestGoModuleAbove(index.rootAbs); ok {
			modules = append(modules, module)
		}
	}
	sort.SliceStable(modules, func(i, j int) bool { return len(modules[i].path) > len(modules[j].path) })
	return modules
}

// readGoModule loads the module declared by dir/go.mod, if any.
func readGoModule(dir string) (goModule, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || len(data) > maxGoModBytes {
		return goModule{}, false
	}
	modulePath := goModulePath(data)
	return goModule{path: modulePath, dir: dir}, modulePath != ""
}

// nearestGoModuleAbove walks up from dir's parent to the filesystem root and
// returns the first module found.
func nearestGoModuleAbove(dir string) (goModule, bool) {
	for parent := filepath.Dir(dir); ; parent = filepath.Dir(parent) {
		if module, ok := readGoModule(parent); ok {
			return module, true
		}
		if parent == filepath.Dir(parent) {
			return goModule{}, false
		}
	}
}

// goModulePath extracts the module path from go.mod content.
func goModulePath(data []byte) string {
	for _, raw := range strings.Split(string(data), "\n") {
		line, _, _ := strings.Cut(raw, "//")
		line = strings.TrimSpace(line)
		if line != "module" && !hasAnyPrefix(line, "module ", "module\t", "module\"") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "module"))
		value = strings.Trim(value, "\"`")
		if value == "" || value == "(" || strings.ContainsAny(value, " \t") {
			return ""
		}
		return value
	}
	return ""
}

func goModuleRelPath(rootAbs string, modules []goModule, coveragePath string) (string, bool) {
	for _, module := range modules {
		rest, ok := strings.CutPrefix(coveragePath, module.path+"/")
		if !ok {
			continue
		}
		// The most specific module owns the import path; if the file is not
		// there, a shorter module path cannot own it either.
		return fileUnderRoot(rootAbs, filepath.Join(module.dir, filepath.FromSlash(rest)))
	}
	return "", false
}
