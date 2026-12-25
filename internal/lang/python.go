package lang

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	pyprojectFile     = "pyproject.toml"
	pythonPackageInit = "__init__.py" // marks a directory as an importable package
	pythonSrcDir      = "src"         // conventional src/ layout root
)

// pythonCoverageTarget chooses the value for pytest's --cov: the configured
// coverage source, else the project's own package, else the single package in
// a src/ layout, else the whole project.
func pythonCoverageTarget(root string) string {
	if target := pythonCoverageSourceFromPyproject(filepath.Join(root, pyprojectFile)); target != "" {
		return target
	}
	if target := pythonPackageFromPyproject(filepath.Join(root, pyprojectFile), root); target != "" {
		return target
	}
	if target := pythonPackageFromSrc(root); target != "" {
		return target
	}
	return "."
}

var (
	coverageSourcePattern = regexp.MustCompile(`(?m)^\s*source\s*=\s*\[([^\]]+)\]`)
	projectNamePattern    = regexp.MustCompile(`(?m)^\s*name\s*=\s*["']([^"']+)["']`)
	tomlAnyHeaderPattern  = regexp.MustCompile(`(?m)^\s*\[[^\]]+\]\s*$`)
)

// pyprojectValue returns the first capture of pattern inside the named table of
// the pyproject file at path, or "" when the file, table or key is absent.
func pyprojectValue(path, table string, pattern *regexp.Regexp) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	block := tomlBlock(string(data), table)
	if block == "" {
		return ""
	}
	match := pattern.FindStringSubmatch(block)
	if len(match) < 2 {
		return ""
	}
	return match[1]
}

// pythonCoverageSourceFromPyproject returns the first [tool.coverage.run]
// source entry that names production code rather than the project root or tests.
func pythonCoverageSourceFromPyproject(path string) string {
	sources := pyprojectValue(path, "tool.coverage.run", coverageSourcePattern)
	if sources == "" {
		return ""
	}
	for raw := range strings.SplitSeq(sources, ",") {
		source := strings.Trim(strings.TrimSpace(raw), `"'`)
		if source != "" && source != "." && source != "tests" && !strings.HasPrefix(source, "tests/") {
			return source
		}
	}
	return ""
}

// pythonPackageFromPyproject returns the import name derived from [project]
// name when that package actually exists in the project.
func pythonPackageFromPyproject(path, root string) string {
	name := strings.ReplaceAll(pyprojectValue(path, "project", projectNamePattern), "-", "_")
	if name != "" && pythonPackageExists(root, name) {
		return name
	}
	return ""
}

// pythonPackageFromSrc returns the package under src/ when there is exactly one.
func pythonPackageFromSrc(root string) string {
	src := filepath.Join(root, pythonSrcDir)
	entries, err := os.ReadDir(src)
	if err != nil {
		return ""
	}
	var packages []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if exists(filepath.Join(src, entry.Name(), pythonPackageInit)) {
			packages = append(packages, entry.Name())
		}
	}
	if len(packages) == 1 {
		return packages[0]
	}
	return ""
}

func pythonPackageExists(root, name string) bool {
	return exists(filepath.Join(root, pythonSrcDir, name, pythonPackageInit)) ||
		exists(filepath.Join(root, name, pythonPackageInit))
}

// tomlBlock returns the body of the named TOML table: the text between its
// header and the next table header.
func tomlBlock(data, name string) string {
	header := regexp.MustCompile(`(?m)^\s*\[` + regexp.QuoteMeta(name) + `\]\s*$`)
	loc := header.FindStringIndex(data)
	if loc == nil {
		return ""
	}
	rest := data[loc[1]:]
	if next := tomlAnyHeaderPattern.FindStringIndex(rest); next != nil {
		rest = rest[:next[0]]
	}
	return rest
}
