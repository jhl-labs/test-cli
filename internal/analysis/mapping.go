package analysis

import (
	"bufio"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

const maxTestMappings = 500

// maxImportLines bounds the import-like lines kept per test file.
const maxImportLines = 200

// minImportStemLength avoids matching very short names inside unrelated
// import lines.
const minImportStemLength = 3

// testFileStat is the per-test-file evidence collected during the scanProject
// walk that feeds test-source mapping and assertion-density diagnostics.
type testFileStat struct {
	Path       string
	Language   string
	Assertions int
	TestFuncs  int
	imports    string // lowercased import-ish lines for fallback matching
}

// countTestSignals counts assertion calls and test functions with portable,
// per-language lexical patterns. Like the smell rules, it is a ranking signal
// rather than an exact framework-aware count.
func countTestSignals(data []byte, language string) (asserts, funcs int) {
	profile := languageProfiles[language]
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "//") || (profile.hashComments && strings.HasPrefix(line, "#")) {
			continue
		}
		if containsAny(line, profile.assertPatterns...) {
			asserts++
		}
		if declaresTest(line, profile.testFuncPatterns) {
			funcs++
		}
	}
	return asserts, funcs
}

// declaresTest matches a test declaration: keyword patterns ("func Test")
// only at the start of the line, attribute and call patterns anywhere.
func declaresTest(line string, patterns []string) bool {
	for _, p := range patterns {
		if strings.HasPrefix(line, p) || (p[0] != 'f' && strings.Contains(line, p)) {
			return true
		}
	}
	return false
}

// importRefs joins the lowercased import-like lines of a test file so a source
// file stem can be matched as a fallback when name conventions fail.
func importRefs(data []byte) string {
	var b strings.Builder
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	lines := 0
	for sc.Scan() && lines < maxImportLines {
		line := strings.TrimSpace(strings.ToLower(sc.Text()))
		if hasAnyPrefix(line, "import", "from ", "use ", "using ", "mod ", "const ", "require", "#include") {
			b.WriteString(line)
			b.WriteByte('\n')
			lines++
		}
	}
	return b.String()
}

// testName is a test file's location and lowercased name parts.
type testName struct {
	dir  string // slash-separated directory
	base string // lowercased file name
	stem string // base without extension
}

// mappedByName reports whether test (basename, no dir) matches the naming
// convention for source stem in the given language.
func mappedByName(language, sourceDir, sourceStem, testPath string) bool {
	base := strings.ToLower(filepath.Base(testPath))
	test := testName{dir: filepath.ToSlash(filepath.Dir(testPath)), base: base, stem: strings.TrimSuffix(base, filepath.Ext(base))}
	suffixed := slices.Contains([]string{sourceStem + "test", sourceStem + "tests"}, test.stem)
	switch language {
	case langGo:
		// Go tests exercise their whole package: any _test.go in the same
		// directory covers every sibling source file, whether or not the
		// filenames correspond.
		return test.dir == sourceDir && strings.HasSuffix(test.stem, "_test")
	case langPython:
		return test.stem == "test_"+sourceStem || test.stem == sourceStem+"_test"
	case langTypeScript:
		return hasAnyPrefix(test.base, sourceStem+".test.", sourceStem+".spec.")
	case langJava:
		// Java tests conventionally mirror the package under src/test/java and
		// can reference same-package classes without an import statement.
		return suffixed || strings.Replace(test.dir, "/test/", "/main/", 1) == sourceDir
	case langCSharp:
		return suffixed
	}
	// Rust maps via inline #[cfg(test)] or the import fallback.
	return false
}

// mappingSource is a production file with the name parts tests are matched on.
type mappingSource struct {
	stat       sourceFileStat
	dir        string // slash-separated directory
	stem       string // lowercased base name without extension
	importStem string // name tests import the file by
}

func newMappingSource(stat sourceFileStat) mappingSource {
	base := strings.ToLower(filepath.Base(stat.Path))
	source := mappingSource{stat: stat, dir: filepath.ToSlash(filepath.Dir(stat.Path)), stem: strings.TrimSuffix(base, filepath.Ext(base))}
	source.importStem = source.stem
	// Package entry points are imported by their package (directory) name,
	// not their file name.
	if slices.Contains([]string{"__init__", "index", "lib", "mod"}, source.stem) {
		if parent := strings.ToLower(filepath.Base(source.dir)); parent != "." && parent != "/" {
			source.importStem = parent
		}
	}
	return source
}

// exercisedBy reports whether a test file appears to cover the source: by
// name convention first and import mention second.
func (s mappingSource) exercisedBy(test testFileStat) bool {
	if test.Language != s.stat.Language {
		return false
	}
	if mappedByName(s.stat.Language, s.dir, s.stem, test.Path) {
		return true
	}
	return len(s.importStem) >= minImportStemLength && strings.Contains(test.imports, s.importStem)
}

func (s mappingSource) mapping(tests []testFileStat) model.TestMapping {
	m := model.TestMapping{SourcePath: s.stat.Path, Language: s.stat.Language, Heuristic: true}
	if s.stat.Language == langRust && s.stat.InlineTests {
		m.TestPaths = append(m.TestPaths, s.stat.Path)
		m.AssertionCount += s.stat.InlineAssertions
		m.TestFuncCount += s.stat.InlineTestFuncs
	}
	for _, t := range tests {
		if s.exercisedBy(t) {
			m.TestPaths = append(m.TestPaths, t.Path)
			m.AssertionCount += t.Assertions
			m.TestFuncCount += t.TestFuncs
		}
	}
	return m
}

// buildTestMappings links each production source file to the test files that
// appear to exercise it, by name convention first and import mention second.
// It returns the (capped) mappings and the full unmapped-source count over
// coverage-expected files.
func buildTestMappings(root string, sources []sourceFileStat, tests []testFileStat) ([]model.TestMapping, int) {
	if len(sources) == 0 {
		return nil, 0
	}
	mappings := make([]model.TestMapping, 0, len(sources))
	unmapped := 0
	for _, stat := range sources {
		source := newMappingSource(stat)
		// Benchmark harness code is not expected to have tests.
		if hasAnySuffix(source.stem, "benchmark", "benchmarks") {
			continue
		}
		m := source.mapping(tests)
		if len(m.TestPaths) == 0 && coverageExpected(root, stat.Path, stat.Language) {
			unmapped++
		}
		mappings = append(mappings, m)
	}
	sort.SliceStable(mappings, func(i, j int) bool {
		ui, uj := len(mappings[i].TestPaths) == 0, len(mappings[j].TestPaths) == 0
		if ui != uj {
			return ui
		}
		return mappings[i].SourcePath < mappings[j].SourcePath
	})
	return capped(mappings, maxTestMappings), unmapped
}
