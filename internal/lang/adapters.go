package lang

// The adapter definitions below encode sensible defaults for each ecosystem.
// Commands write their native artifacts into the per-language raw output
// directory ({out}) so that ingestion is deterministic. Every command can be
// overridden per project via .test-cli.yaml (see internal/config).

func python() *Adapter {
	return &Adapter{
		Name:    "python",
		Title:   "Python",
		Markers: []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "tox.ini", "Pipfile"},
		// A stray helper script in a non-Python repository is not evidence that
		// pytest should run for the whole project. Without packaging/test markers,
		// detect Python only from conventional test module names.
		Globs: []string{"test_*.py", "*_test.py", "tests/*.py"},
		Commands: []Command{{
			Args: []string{
				"pytest",
				"--junitxml={out}/junit.xml",
				"--cov={python-cov-target}",
				"--cov-report=xml:{out}/coverage.xml",
			},
		}},
		TestGlobs: []string{"junit.xml"},
		CovGlobs:  []string{"coverage.xml"},
		Checks: []Probe{
			{Label: "pytest", Args: []string{"pytest", "--version"}},
			{Label: "pytest-cov", Args: []string{"pytest", "--help"}, Contains: "--cov"},
		},
		DocsURL: "https://docs.pytest.org/",
	}
}

func typescript() *Adapter {
	return &Adapter{
		Name:    "typescript",
		Title:   "TypeScript / JavaScript",
		Markers: []string{"package.json", "tsconfig.json"},
		Commands: []Command{{
			Args: []string{
				"node", "{root}/node_modules/jest/bin/jest.js",
				"--ci",
				"--reporters=default",
				"--reporters=jest-junit",
				"--coverage",
				"--coverageReporters=cobertura",
				"--coverageDirectory={out}",
			},
		}},
		// jest-junit honors JEST_JUNIT_OUTPUT_FILE (set by the runner); cobertura
		// lands in the coverage directory.
		TestGlobs: []string{"junit.xml"},
		CovGlobs:  []string{"cobertura-coverage.xml", "coverage.xml"},
		Checks: []Probe{
			{Label: "local Jest", Args: []string{"node", "-e", "require.resolve('jest/package.json')"}},
			{Label: "jest-junit reporter", Args: []string{"node", "-e", "require.resolve('jest-junit')"}},
		},
		DocsURL: "https://jestjs.io/",
	}
}

func golang() *Adapter {
	return &Adapter{
		Name:    "go",
		Title:   "Go",
		Markers: []string{"go.mod"},
		Commands: []Command{{
			Args:   []string{"go", "test", "./...", "-json", "-coverprofile={out}/coverage.out"},
			Stdout: "gotest.json",
		}},
		TestGlobs: []string{"gotest.json"},
		CovGlobs:  []string{"coverage.out"},
		Checks:    []Probe{{Label: "Go", Args: []string{"go", "version"}}},
		DocsURL:   "https://pkg.go.dev/testing",
	}
}

func rust() *Adapter {
	return &Adapter{
		Name:    "rust",
		Title:   "Rust",
		Markers: []string{"Cargo.toml"},
		Commands: []Command{{
			// cargo-llvm-cov drives nextest and emits Cobertura in one pass.
			Args: []string{
				"cargo", "llvm-cov", "--cobertura",
				"--output-path", "{out}/coverage.xml",
				"nextest",
				"--tool-config-file", "test-cli:{out}/nextest.toml",
			},
		}},
		// The runner writes nextest.toml into {out}, so JUnit evidence is emitted
		// without requiring every target repository to carry test-cli-specific
		// nextest configuration. Repository configuration still has higher
		// precedence than this tool config.
		TestGlobs: []string{"junit.xml", "target/nextest/*/junit.xml"},
		CovGlobs:  []string{"coverage.xml"},
		Checks: []Probe{
			{Label: "cargo-llvm-cov", Args: []string{"cargo", "llvm-cov", "--version"}},
			{Label: "cargo-nextest", Args: []string{"cargo", "nextest", "--version"}},
		},
		DocsURL: "https://nexte.st/",
	}
}

func csharp() *Adapter {
	return &Adapter{
		Name:  "csharp",
		Title: "C# / .NET",
		Globs: []string{"*.csproj", "*.sln", "*.fsproj"},
		Commands: []Command{{
			Args: []string{
				"dotnet", "test",
				"--logger", "junit;LogFilePath={out}/{assembly}-junit.xml",
				"--collect", "XPlat Code Coverage",
				"--results-directory", "{out}",
			},
		}},
		TestGlobs: []string{"*-junit.xml", "junit.xml"},
		CovGlobs:  []string{"**/coverage.cobertura.xml", "*/coverage.cobertura.xml", "coverage.cobertura.xml"},
		Checks: []Probe{
			{Label: ".NET SDK", Args: []string{"dotnet", "--version"}},
			{Label: "JunitXml.TestLogger package", Files: []string{"*.csproj", "*/*.csproj", "Directory.Packages.props", "*/*.props"}, Contains: "JunitXml.TestLogger"},
			{Label: "coverlet.collector package", Files: []string{"*.csproj", "*/*.csproj", "Directory.Packages.props", "*/*.props"}, Contains: "coverlet.collector"},
		},
		DocsURL: "https://learn.microsoft.com/dotnet/core/testing/",
	}
}

func java() *Adapter {
	return &Adapter{
		Name:    "java",
		Title:   "Java / Kotlin (JVM)",
		Markers: []string{"pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts"},
		// CommandsFor selects Maven or Gradle from the project markers.
		Commands: mavenCommands(),
		TestGlobs: []string{
			"target/surefire-reports/TEST-*.xml",
			"**/surefire-reports/TEST-*.xml",
			"build/test-results/test/TEST-*.xml",
		},
		CovGlobs: []string{
			"target/site/jacoco/jacoco.xml",
			"**/jacoco/jacoco.xml",
			"build/reports/jacoco/test/jacocoTestReport.xml",
			"**/jacocoTestReport.xml",
		},
		DocsURL: "https://www.jacoco.org/jacoco/",
	}
}

// mavenCommands is the Maven test+coverage invocation. prepare-agent is
// required for a clean checkout; report alone only renders a pre-existing
// jacoco.exec file and can silently produce no coverage on first run.
func mavenCommands() []Command {
	return []Command{{Args: []string{"mvn", "-B", "-Dmaven.test.failure.ignore=true", "org.jacoco:jacoco-maven-plugin:prepare-agent", "test", "org.jacoco:jacoco-maven-plugin:report"}}}
}

// gradleCommands is the Gradle test+coverage invocation for the given Gradle
// executable (wrapper or system install).
func gradleCommands(gradle string) []Command {
	return []Command{{Args: []string{gradle, "--no-daemon", "--continue", "test", "jacocoTestReport"}}}
}

// gradleProbes are the prerequisites of gradleCommands.
func gradleProbes(gradle string) []Probe {
	return []Probe{
		{Label: "Gradle", Args: []string{gradle, "--version"}},
		{Label: "Gradle jacocoTestReport task", Args: []string{gradle, "--no-daemon", "tasks", "--all", "--console=plain"}, Contains: "jacocoTestReport"},
	}
}
