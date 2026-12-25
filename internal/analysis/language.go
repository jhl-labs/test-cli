package analysis

import (
	"path/filepath"
	"slices"
	"strings"
)

// Language keys shared by the scanner, mapping, and change analysis.
const langPython = "python"
const langTypeScript = "typescript"
const langGo = "go"
const langRust = "rust"
const langCSharp = "csharp"
const langJava = "java"

// testFileRule is the naming convention that marks a file as test code. base
// is the lowercased file name, stem the base without extension, and path the
// lowercased slash path with a leading "/".
type testFileRule struct {
	baseNames    []string
	basePrefixes []string
	baseSuffixes []string
	baseContains []string
	stemSuffixes []string
	pathContains []string
}

// languageProfile holds the portable lexical conventions of one ecosystem.
// Every rule built on it is a ranking heuristic, not a parser.
type languageProfile struct {
	hashComments     bool     // "#" starts a line comment
	branchKeywords   []string // decision keywords beyond if/for/case
	testFile         testFileRule
	focusedMarkers   []string
	disabledMarkers  []string
	hardWaitMarkers  []string
	assertPatterns   []string
	testFuncPatterns []string
}

var languageProfiles = map[string]languageProfile{
	langPython: {
		hashComments:     true,
		branchKeywords:   []string{"while", "elif", "except"},
		testFile:         testFileRule{baseNames: []string{"conftest.py"}, basePrefixes: []string{"test_"}, baseSuffixes: []string{"_test.py"}, pathContains: []string{"/tests/", "/test/"}},
		disabledMarkers:  []string{"@pytest.mark.skip", "@unittest.skip", "pytest.skip("},
		hardWaitMarkers:  []string{"time.sleep("},
		assertPatterns:   []string{"assert ", "self.assert", "pytest.raises"},
		testFuncPatterns: []string{"def test_"},
	},
	langTypeScript: {
		branchKeywords:   []string{"while", "catch", "switch"},
		testFile:         testFileRule{baseContains: []string{".test.", ".spec."}, pathContains: []string{"/__tests__/", "/tests/", "/test/"}},
		focusedMarkers:   []string{".only(", ".only (", "fdescribe(", "fdescribe (", "fit(", "fit ("},
		disabledMarkers:  []string{".skip(", ".skip (", "xdescribe(", "xdescribe (", "xit(", "xit ("},
		hardWaitMarkers:  []string{"setTimeout(", "setTimeout ("},
		assertPatterns:   []string{"expect(", "assert.", ".toBe", ".toEqual"},
		testFuncPatterns: []string{"it(", "it (", "test(", "test ("},
	},
	langGo: {
		branchKeywords:   []string{"select", "switch"},
		testFile:         testFileRule{baseSuffixes: []string{"_test.go"}},
		disabledMarkers:  []string{".Skip(", ".Skipf(", ".SkipNow("},
		hardWaitMarkers:  []string{"time.Sleep("},
		assertPatterns:   []string{"t.Error", "t.Fatal", "t.Errorf", "t.Fatalf", "require.", "assert."},
		testFuncPatterns: []string{"func Test"},
	},
	langRust: {
		branchKeywords:   []string{"while", "match"},
		testFile:         testFileRule{pathContains: []string{"/tests/", "/benches/"}},
		disabledMarkers:  []string{"#[ignore"},
		hardWaitMarkers:  []string{"thread::sleep("},
		assertPatterns:   []string{"assert!", "assert_eq!", "assert_ne!", "#[should_panic]"},
		testFuncPatterns: []string{"#[test]"},
	},
	langCSharp: {
		branchKeywords:   []string{"while", "catch", "switch"},
		testFile:         testFileRule{stemSuffixes: []string{"test", "tests"}, pathContains: []string{"/tests/", "/test/"}},
		disabledMarkers:  []string{"[Ignore", "Skip =", "Skip="},
		hardWaitMarkers:  []string{"Thread.Sleep(", "Task.Delay("},
		assertPatterns:   []string{"Assert.", "Should()", ".Should("},
		testFuncPatterns: []string{"[Fact]", "[Test]", "[TestMethod]"},
	},
	langJava: {
		branchKeywords:   []string{"while", "catch", "switch"},
		testFile:         testFileRule{stemSuffixes: []string{"test", "tests"}, pathContains: []string{"/src/test/", "/tests/"}},
		disabledMarkers:  []string{"@Disabled", "@Ignore"},
		hardWaitMarkers:  []string{"Thread.sleep("},
		assertPatterns:   []string{"assert", "Assert.", "assertThat", "verify("},
		testFuncPatterns: []string{"@Test"},
	},
}

var languageByExtension = map[string]string{
	".py":   langPython,
	".ts":   langTypeScript,
	".tsx":  langTypeScript,
	".js":   langTypeScript,
	".jsx":  langTypeScript,
	".mjs":  langTypeScript,
	".cjs":  langTypeScript,
	".go":   langGo,
	".rs":   langRust,
	".cs":   langCSharp,
	".java": langJava,
	".kt":   langJava,
	".kts":  langJava,
}

// sourceLanguage maps a file name to its language key, or "" when the file is
// not production-executable source in a supported ecosystem.
func sourceLanguage(name string) string {
	lower := strings.ToLower(filepath.ToSlash(name))
	if nonExecutableSource(filepath.Base(lower)) {
		return ""
	}
	return languageByExtension[filepath.Ext(lower)]
}

// nonExecutableSource reports build metadata and declaration-only files. They
// are source-like text but not production executable lines; including them
// would create impossible changed-coverage requirements.
func nonExecutableSource(base string) bool {
	if hasAnySuffix(base, ".gradle.kts", ".d.ts") {
		return true
	}
	if slices.Contains([]string{"build.rs", "module-info.java", "package-info.java"}, base) {
		return true
	}
	return typescriptToolingFile(base)
}

func typescriptToolingFile(base string) bool {
	if !hasAnySuffix(base, ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs") {
		return false
	}
	if strings.Contains(base, ".config.") {
		return true
	}
	return hasAnyPrefix(base, "babel.", "commitlint.", "eslint.", "jest.", "next.", "nuxt.", "playwright.", "postcss.", "prettier.", "rollup.", "tailwind.", "vite.", "vitest.", "webpack.")
}

func isTestFile(path, language string) bool {
	rule := languageProfiles[language].testFile
	base := strings.ToLower(filepath.Base(path))
	if slices.Contains(rule.baseNames, base) || hasAnyPrefix(base, rule.basePrefixes...) {
		return true
	}
	if hasAnySuffix(base, rule.baseSuffixes...) || containsAny(base, rule.baseContains...) {
		return true
	}
	if hasAnySuffix(strings.TrimSuffix(base, filepath.Ext(base)), rule.stemSuffixes...) {
		return true
	}
	return containsAny("/"+strings.ToLower(filepath.ToSlash(path)), rule.pathContains...)
}

func ignoredDir(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".hg", ".svn", "node_modules", "vendor", "dist", "build", "target", "bin", "obj", "testdata", "__fixtures__", ".venv", "venv", ".tox", ".pytest_cache", ".mypy_cache", ".next", "coverage", "reports", "out",
		// Non-production code that would distort inventory, coverage
		// expectations, and test-source mapping.
		"docs", "examples", "example", "benchmarks", "bench", "fuzz":
		return true
	default:
		return false
	}
}

func containsAny(s string, values ...string) bool {
	for _, value := range values {
		if strings.Contains(s, value) {
			return true
		}
	}
	return false
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func hasAnySuffix(s string, suffixes ...string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}
