package lang

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestPythonPackageFromSrcRequiresExactlyOnePackage(t *testing.T) {
	if got := pythonPackageFromSrc(t.TempDir()); got != "" {
		t.Errorf("no src directory: got %q, want empty", got)
	}

	single := t.TempDir()
	write(t, filepath.Join(single, "src", "app", "__init__.py"), "")
	write(t, filepath.Join(single, "src", ".hidden", "__init__.py"), "") // dot directories are ignored
	write(t, filepath.Join(single, "src", "notes", "readme.txt"), "")    // not a package
	write(t, filepath.Join(single, "src", "loose.py"), "")               // not a directory
	if got := pythonPackageFromSrc(single); got != "app" {
		t.Errorf("single package: got %q, want app", got)
	}
	if got := pythonCoverageTarget(single); got != "app" {
		t.Errorf("pythonCoverageTarget falls back to src layout: got %q, want app", got)
	}

	ambiguous := t.TempDir()
	write(t, filepath.Join(ambiguous, "src", "one", "__init__.py"), "")
	write(t, filepath.Join(ambiguous, "src", "two", "__init__.py"), "")
	if got := pythonPackageFromSrc(ambiguous); got != "" {
		t.Errorf("two packages are ambiguous: got %q, want empty", got)
	}
	if got := pythonCoverageTarget(ambiguous); got != "." {
		t.Errorf("ambiguous layout: got %q, want .", got)
	}
}

func TestPythonPackageFromPyprojectVerifiesPackageOnDisk(t *testing.T) {
	dir := t.TempDir()
	pyproject := filepath.Join(dir, "pyproject.toml")
	if got := pythonPackageFromPyproject(pyproject, dir); got != "" {
		t.Errorf("missing pyproject: got %q", got)
	}
	write(t, pyproject, "[build-system]\nrequires = []\n")
	if got := pythonPackageFromPyproject(pyproject, dir); got != "" {
		t.Errorf("no [project] table: got %q", got)
	}
	write(t, pyproject, "[project]\nversion = \"1\"\n\n[tool.other]\nname = \"elsewhere\"\n")
	if got := pythonPackageFromPyproject(pyproject, dir); got != "" {
		t.Errorf("name outside [project] must not be used: got %q", got)
	}
	write(t, pyproject, "[project]\nname = 'flat-pkg'\n")
	if got := pythonPackageFromPyproject(pyproject, dir); got != "" {
		t.Errorf("package absent on disk: got %q", got)
	}
	write(t, filepath.Join(dir, "flat_pkg", "__init__.py"), "")
	if got := pythonPackageFromPyproject(pyproject, dir); got != "flat_pkg" {
		t.Errorf("flat layout: got %q, want flat_pkg", got)
	}
}

func TestPythonCoverageSourceSkipsUnusableEntries(t *testing.T) {
	dir := t.TempDir()
	pyproject := filepath.Join(dir, "pyproject.toml")
	write(t, pyproject, "[tool.coverage.run]\nbranch = true\n")
	if got := pythonCoverageSourceFromPyproject(pyproject); got != "" {
		t.Errorf("no source key: got %q", got)
	}
	write(t, pyproject, "[tool.coverage.run]\nsource = [\".\", \"tests/unit\", '', 'pkg', \"other\"]\n")
	if got := pythonCoverageSourceFromPyproject(pyproject); got != "pkg" {
		t.Errorf("first usable source: got %q, want pkg", got)
	}
}

func TestPathExcluded(t *testing.T) {
	root := t.TempDir()
	reports := filepath.Join(root, "reports")
	inside := filepath.Join(reports, "raw", "junit.xml")
	outside := filepath.Join(root, "src", "junit.xml")
	write(t, inside, "x")
	write(t, outside, "x")

	cases := []struct {
		name     string
		path     string
		excluded []string
		want     bool
	}{
		{"file below excluded dir", inside, []string{reports}, true},
		{"excluded dir itself", reports, []string{reports}, true},
		{"sibling is kept", outside, []string{reports}, false},
		{"empty entries are ignored", inside, []string{""}, false},
		{"unresolvable exclusion is skipped, later one applies", inside, []string{filepath.Join(root, "missing"), reports}, true},
		{"unresolvable path is never excluded", filepath.Join(reports, "missing.xml"), []string{reports}, false},
		{"no exclusions", inside, nil, false},
	}
	for _, c := range cases {
		if got := pathExcluded(c.path, c.excluded); got != c.want {
			t.Errorf("%s: pathExcluded = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPathResolvedWithin(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "a", "f.txt")
	write(t, file, "x")
	if !pathResolvedWithin(file, root) {
		t.Error("file beneath base must be within")
	}
	if pathResolvedWithin(file, filepath.Join(root, "a", "f.txt", "nope")) {
		t.Error("unresolvable base must not contain anything")
	}
	if pathResolvedWithin(filepath.Join(root, "missing"), root) {
		t.Error("unresolvable candidate must not be within")
	}
	if pathResolvedWithin(root, filepath.Join(root, "a")) {
		t.Error("parent is not within its child")
	}
}

func TestJavaGradleSelection(t *testing.T) {
	j := Get("java")
	plain := t.TempDir()
	write(t, filepath.Join(plain, "build.gradle"), "")
	wantCmd := []Command{{Args: []string{"gradle", "--no-daemon", "--continue", "test", "jacocoTestReport"}}}
	if got := j.CommandsFor(plain); !reflect.DeepEqual(got, wantCmd) {
		t.Errorf("system gradle commands = %+v", got)
	}
	wantProbes := []Probe{
		{Label: "Gradle", Args: []string{"gradle", "--version"}},
		{Label: "Gradle jacocoTestReport task", Args: []string{"gradle", "--no-daemon", "tasks", "--all", "--console=plain"}, Contains: "jacocoTestReport"},
	}
	if got := j.CapabilityProbes(plain); !reflect.DeepEqual(got, wantProbes) {
		t.Errorf("system gradle probes = %+v", got)
	}

	bat := t.TempDir()
	write(t, filepath.Join(bat, "gradlew.bat"), "")
	if got := j.CommandsFor(bat); got[0].Args[0] != "gradlew.bat" {
		t.Errorf("windows wrapper: argv0 = %q", got[0].Args[0])
	}
	wrapper := t.TempDir()
	write(t, filepath.Join(wrapper, "gradlew"), "")
	write(t, filepath.Join(wrapper, "gradlew.bat"), "")
	if got := j.CapabilityProbes(wrapper); got[0].Args[0] != "./gradlew" || got[1].Args[0] != "./gradlew" {
		t.Errorf("unix wrapper preferred: probes = %+v", got)
	}

	maven := t.TempDir()
	write(t, filepath.Join(maven, "pom.xml"), "")
	write(t, filepath.Join(maven, "gradlew"), "")
	wantMaven := []Command{{Args: []string{"mvn", "-B", "-Dmaven.test.failure.ignore=true", "org.jacoco:jacoco-maven-plugin:prepare-agent", "test", "org.jacoco:jacoco-maven-plugin:report"}}}
	if got := j.CommandsFor(maven); !reflect.DeepEqual(got, wantMaven) {
		t.Errorf("maven commands = %+v", got)
	}
	if got := j.CapabilityProbes(maven); !reflect.DeepEqual(got, []Probe{{Label: "Maven", Args: []string{"mvn", "--version"}}}) {
		t.Errorf("maven probes = %+v", got)
	}

	g := Get("go")
	if !reflect.DeepEqual(g.CommandsFor(maven), g.Commands) || !reflect.DeepEqual(g.CapabilityProbes(maven), g.Checks) {
		t.Error("non-JVM adapters return their declared commands and checks unchanged")
	}
}

func TestGlobMatchLooksOneLevelDeepOnly(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".hidden", "a.sln"), "")
	write(t, filepath.Join(root, "x", "y", "b.sln"), "")
	if globMatch(root, "*.sln") {
		t.Error("hidden and two-level-deep matches must not count")
	}
	write(t, filepath.Join(root, "x", "c.sln"), "")
	if !globMatch(root, "*.sln") {
		t.Error("one-level-deep match must count")
	}
	if globMatch(filepath.Join(root, "missing"), "*.sln") {
		t.Error("missing root never matches")
	}
}

func TestDoublestarMatch(t *testing.T) {
	cases := []struct {
		pattern, value string
		want           bool
	}{
		{"**/jacoco.xml", "jacoco.xml", true},
		{"**/jacoco.xml", "a/b/jacoco.xml", true},
		{"**/jacoco/jacoco.xml", "a/jacoco.xml", false},
		{"a/**", "a", true},
		{"a/**/b/*.xml", "a/x/y/b/r.xml", true},
		{"a/**/b/*.xml", "a/x/y/c/r.xml", false},
		{"a/[", "a/[", false}, // malformed segment patterns never match
		{"a/b", "a", false},
	}
	for _, c := range cases {
		if got := doublestarMatch(c.pattern, c.value); got != c.want {
			t.Errorf("doublestarMatch(%q, %q) = %v, want %v", c.pattern, c.value, got, c.want)
		}
	}
}

// The registry is declarative data consumed by run, detect and doctor. Pin the
// complete value of every adapter so restructuring the definitions cannot
// silently change a command, glob or probe.
func TestRegistryAdapterDefinitionsAreStable(t *testing.T) {
	csprojFiles := []string{"*.csproj", "*/*.csproj", "Directory.Packages.props", "*/*.props"}
	want := []*Adapter{
		{
			Name: "python", Title: "Python",
			Markers:   []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "tox.ini", "Pipfile"},
			Globs:     []string{"test_*.py", "*_test.py", "tests/*.py"},
			Commands:  []Command{{Args: []string{"pytest", "--junitxml={out}/junit.xml", "--cov={python-cov-target}", "--cov-report=xml:{out}/coverage.xml"}}},
			TestGlobs: []string{"junit.xml"}, CovGlobs: []string{"coverage.xml"},
			Checks: []Probe{
				{Label: "pytest", Args: []string{"pytest", "--version"}},
				{Label: "pytest-cov", Args: []string{"pytest", "--help"}, Contains: "--cov"},
			},
			DocsURL: "https://docs.pytest.org/",
		},
		{
			Name: "typescript", Title: "TypeScript / JavaScript",
			Markers:   []string{"package.json", "tsconfig.json"},
			Commands:  []Command{{Args: []string{"node", "{root}/node_modules/jest/bin/jest.js", "--ci", "--reporters=default", "--reporters=jest-junit", "--coverage", "--coverageReporters=cobertura", "--coverageDirectory={out}"}}},
			TestGlobs: []string{"junit.xml"}, CovGlobs: []string{"cobertura-coverage.xml", "coverage.xml"},
			Checks: []Probe{
				{Label: "local Jest", Args: []string{"node", "-e", "require.resolve('jest/package.json')"}},
				{Label: "jest-junit reporter", Args: []string{"node", "-e", "require.resolve('jest-junit')"}},
			},
			DocsURL: "https://jestjs.io/",
		},
		{
			Name: "go", Title: "Go",
			Markers:   []string{"go.mod"},
			Commands:  []Command{{Args: []string{"go", "test", "./...", "-json", "-coverprofile={out}/coverage.out"}, Stdout: "gotest.json"}},
			TestGlobs: []string{"gotest.json"}, CovGlobs: []string{"coverage.out"},
			Checks:  []Probe{{Label: "Go", Args: []string{"go", "version"}}},
			DocsURL: "https://pkg.go.dev/testing",
		},
		{
			Name: "rust", Title: "Rust",
			Markers:   []string{"Cargo.toml"},
			Commands:  []Command{{Args: []string{"cargo", "llvm-cov", "--cobertura", "--output-path", "{out}/coverage.xml", "nextest", "--tool-config-file", "test-cli:{out}/nextest.toml"}}},
			TestGlobs: []string{"junit.xml", "target/nextest/*/junit.xml"}, CovGlobs: []string{"coverage.xml"},
			Checks: []Probe{
				{Label: "cargo-llvm-cov", Args: []string{"cargo", "llvm-cov", "--version"}},
				{Label: "cargo-nextest", Args: []string{"cargo", "nextest", "--version"}},
			},
			DocsURL: "https://nexte.st/",
		},
		{
			Name: "csharp", Title: "C# / .NET",
			Globs:     []string{"*.csproj", "*.sln", "*.fsproj"},
			Commands:  []Command{{Args: []string{"dotnet", "test", "--logger", "junit;LogFilePath={out}/{assembly}-junit.xml", "--collect", "XPlat Code Coverage", "--results-directory", "{out}"}}},
			TestGlobs: []string{"*-junit.xml", "junit.xml"},
			CovGlobs:  []string{"**/coverage.cobertura.xml", "*/coverage.cobertura.xml", "coverage.cobertura.xml"},
			Checks: []Probe{
				{Label: ".NET SDK", Args: []string{"dotnet", "--version"}},
				{Label: "JunitXml.TestLogger package", Files: csprojFiles, Contains: "JunitXml.TestLogger"},
				{Label: "coverlet.collector package", Files: csprojFiles, Contains: "coverlet.collector"},
			},
			DocsURL: "https://learn.microsoft.com/dotnet/core/testing/",
		},
		{
			Name: "java", Title: "Java / Kotlin (JVM)",
			Markers:   []string{"pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts"},
			Commands:  []Command{{Args: []string{"mvn", "-B", "-Dmaven.test.failure.ignore=true", "org.jacoco:jacoco-maven-plugin:prepare-agent", "test", "org.jacoco:jacoco-maven-plugin:report"}}},
			TestGlobs: []string{"target/surefire-reports/TEST-*.xml", "**/surefire-reports/TEST-*.xml", "build/test-results/test/TEST-*.xml"},
			CovGlobs:  []string{"target/site/jacoco/jacoco.xml", "**/jacoco/jacoco.xml", "build/reports/jacoco/test/jacocoTestReport.xml", "**/jacocoTestReport.xml"},
			DocsURL:   "https://www.jacoco.org/jacoco/",
		},
	}
	if len(Registry) != len(want) {
		t.Fatalf("registry has %d adapters, want %d", len(Registry), len(want))
	}
	for i, w := range want {
		if !reflect.DeepEqual(Registry[i], w) {
			t.Errorf("adapter %s changed:\n got %+v\nwant %+v", w.Name, Registry[i], w)
		}
	}
}
