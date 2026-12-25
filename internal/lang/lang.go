// Package lang holds the per-language adapters. An adapter knows how to (a)
// detect that a language is present in a project, (b) run that language's tests
// with coverage, and (c) where the resulting native artifacts land. The
// artifacts themselves are parsed by the ingest package, which sniffs formats,
// so adapters stay small and declarative.
package lang

import (
	"path/filepath"
	"strings"
)

// Command is a single shell-less invocation. {out} is replaced with the raw
// output directory for the language and {root} with the project root. When
// Stdout is set, the command's standard output is redirected to {out}/<Stdout>.
type Command struct {
	Args   []string
	Stdout string
}

// Probe describes one capability required by an adapter's default command.
// Every probe must execute successfully; Contains optionally requires a token
// in the combined output (useful for plugins exposed through a parent tool).
type Probe struct {
	Label          string
	Args           []string
	Files          []string
	Contains       string
	ExecutableOnly bool
}

// Adapter is the declarative description of how to test one language.
type Adapter struct {
	Name     string   // canonical id: python, typescript, go, rust, csharp, java
	Title    string   // human label
	Markers  []string // files/dirs whose presence (in root) signals this language
	Globs    []string // shell globs (matched in root and one level deep)
	Commands []Command
	// TestGlobs and CovGlobs locate native artifacts after the run. Patterns are
	// resolved relative to the raw output dir first, then the project root.
	TestGlobs []string
	CovGlobs  []string
	Checks    []Probe // capabilities required by the default command
	DocsURL   string
}

// Registry is the ordered list of supported languages.
var Registry = []*Adapter{
	python(),
	typescript(),
	golang(),
	rust(),
	csharp(),
	java(),
}

// Names returns the canonical ids of every supported language.
func Names() []string {
	out := make([]string, len(Registry))
	for i, a := range Registry {
		out[i] = a.Name
	}
	return out
}

// Get returns the adapter with the given canonical name, or nil.
func Get(name string) *Adapter {
	for _, a := range Registry {
		if a.Name == name {
			return a
		}
	}
	return nil
}

// Detect returns the adapters whose markers are present under root, in
// Registry order (stable).
func Detect(root string) []*Adapter {
	var found []*Adapter
	for _, a := range Registry {
		if a.Present(root) {
			found = append(found, a)
		}
	}
	return found
}

// Present reports whether this language is detected under root.
func (a *Adapter) Present(root string) bool {
	for _, m := range a.Markers {
		if exists(filepath.Join(root, m)) {
			return true
		}
	}
	for _, g := range a.Globs {
		if globMatch(root, g) {
			return true
		}
	}
	return false
}

// InferSourceLanguage returns the canonical language id for a source path.
// It is used when a generic coverage format does not carry ecosystem metadata.
func InferSourceLanguage(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".py":
		return "python"
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		return "typescript"
	case ".go":
		return "go"
	case ".rs":
		return "rust"
	case ".cs":
		return "csharp"
	case ".java", ".kt", ".kts":
		return "java"
	default:
		return ""
	}
}

// CommandsFor returns the default commands selected for this project. JVM
// projects are dispatched to Maven or Gradle from their build markers instead
// of unconditionally invoking Maven.
func (a *Adapter) CommandsFor(root string) []Command {
	switch {
	case a.Name != "java":
		return a.Commands
	case usesMaven(root):
		return mavenCommands()
	default:
		return gradleCommands(gradleExecutable(root))
	}
}

// CapabilityProbes returns the exact prerequisites for CommandsFor. Gradle's
// JaCoCo report task is checked because an installed Gradle binary alone cannot
// produce the artifact that test-cli promises to ingest.
func (a *Adapter) CapabilityProbes(root string) []Probe {
	switch {
	case a.Name != "java":
		return a.Checks
	case usesMaven(root):
		return []Probe{{Label: "Maven", Args: []string{"mvn", "--version"}}}
	default:
		return gradleProbes(gradleExecutable(root))
	}
}

// usesMaven reports whether a JVM project is built with Maven. A pom.xml wins
// over Gradle markers when both are present.
func usesMaven(root string) bool {
	return exists(filepath.Join(root, "pom.xml"))
}

// gradleExecutable prefers the project's Gradle wrapper over a system install.
func gradleExecutable(root string) string {
	if exists(filepath.Join(root, "gradlew")) {
		return "./gradlew"
	}
	if exists(filepath.Join(root, "gradlew.bat")) {
		return "gradlew.bat"
	}
	return "gradle"
}

// Render replaces {out} and {root} placeholders in a command's arguments.
func (c Command) Render(out, root string) []string {
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		a = strings.ReplaceAll(a, "{out}", out)
		a = strings.ReplaceAll(a, "{root}", root)
		if strings.Contains(a, "{python-cov-target}") {
			a = strings.ReplaceAll(a, "{python-cov-target}", pythonCoverageTarget(root))
		}
		args[i] = a
	}
	return args
}
