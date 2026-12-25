package runner

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/ingest"
	"github.com/jhl-labs/test-cli/internal/lang"
	"github.com/jhl-labs/test-cli/internal/model"
)

// ingestAdapterTests parses the language's test reports into the report. When
// the test command failed but its artifacts show no failure, a synthetic error
// case is added so the failure cannot be hidden by passing evidence.
func (p *pipeline) ingestAdapterTests(language string, found adapterArtifacts) {
	report := p.report
	casesBefore := testCaseCount(report.Test.Suites)
	suitesBefore := len(report.Test.Suites)
	for _, tf := range found.tests {
		suites, format, err := ingest.LoadTests(tf, language)
		if err != nil {
			p.skipArtifact(language, "test report", tf, err)
			continue
		}
		p.logf("  %s: parsed %d suite(s) from %s [%s]", language, len(suites), filepath.Base(tf), format)
		report.Test.Suites = append(report.Test.Suites, suites...)
		p.langSet[language] = true
	}
	if len(found.commandFailures) > 0 && testCaseCount(report.Test.Suites) > casesBefore && !hasTestFailure(report.Test.Suites[suitesBefore:]) {
		p.recordCommandFailure(language, strings.Join(found.commandFailures, "; "))
	}
	if !p.opts.NoRun && testCaseCount(report.Test.Suites) == casesBefore {
		p.withoutTests = append(p.withoutTests, language)
	}
}

// recordCommandFailure adds the synthetic suite and message that surface a
// failed test command whose artifacts otherwise look healthy.
func (p *pipeline) recordCommandFailure(language, detail string) {
	p.report.Test.Suites = append(p.report.Test.Suites, model.TestSuite{
		Name: language + " command", Language: language,
		Cases: []model.TestCase{{
			Name: "[command]", Status: model.StatusError,
			Message: "test command exited unsuccessfully", Detail: detail,
		}},
	})
	p.report.Messages = append(p.report.Messages, fmt.Sprintf("%s: test command failed despite producing non-failing test artifacts (%s)", language, detail))
}

// ingestAdapterCoverage parses the language's coverage artifacts into the report.
func (p *pipeline) ingestAdapterCoverage(language string, coverageFiles []string) {
	for _, cf := range coverageFiles {
		artifact, err := ingest.LoadCoverageArtifact(cf, language)
		if err != nil {
			p.skipArtifact(language, "coverage", cf, err)
			continue
		}
		alignCoveragePaths(artifact.Files, artifact.SourceRoots, p.opts.Root)
		p.logf("  %s: parsed %d file(s) from %s [%s]", language, len(artifact.Files), filepath.Base(cf), artifact.Format)
		p.report.Coverage.Files = append(p.report.Coverage.Files, artifact.Files...)
		p.langSet[language] = true
	}
}

// skipArtifact records a discovered artifact that could not be parsed.
func (p *pipeline) skipArtifact(language, kind, file string, err error) {
	p.report.Messages = append(p.report.Messages, fmt.Sprintf("%s: skipped %s %s (%v)", language, kind, filepath.Base(file), err))
}

// ingestExplicit parses the artifacts named on the command line, attributing
// each to a language from the explicit hint, its format, or its location.
func (p *pipeline) ingestExplicit() {
	explicitHint := ""
	if len(p.opts.Languages) == 1 {
		explicitHint = p.opts.Languages[0]
	}
	for _, tf := range uniquePaths(p.opts.IngestTests) {
		hint := firstNonEmptyLanguage(explicitHint, artifactPathLanguage(tf))
		suites, format, err := ingest.LoadTests(tf, hint)
		if err != nil {
			p.explicitIngestFailed(tf, err)
			continue
		}
		hint = languageHint(format, hint)
		for i := range suites {
			defaultLanguage(&suites[i].Language, hint, suites[i].File)
		}
		p.logf("ingest: %d suite(s) from %s [%s]", len(suites), filepath.Base(tf), format)
		p.report.Test.Suites = append(p.report.Test.Suites, suites...)
	}
	for _, cf := range uniquePaths(p.opts.IngestCoverage) {
		hint := firstNonEmptyLanguage(explicitHint, artifactPathLanguage(cf))
		artifact, err := ingest.LoadCoverageArtifact(cf, hint)
		if err != nil {
			p.explicitIngestFailed(cf, err)
			continue
		}
		alignCoveragePaths(artifact.Files, artifact.SourceRoots, p.opts.Root)
		hint = languageHint(artifact.Format, hint)
		for i := range artifact.Files {
			defaultLanguage(&artifact.Files[i].Language, hint, artifact.Files[i].Path)
		}
		p.logf("ingest: %d file(s) from %s [%s]", len(artifact.Files), filepath.Base(cf), artifact.Format)
		p.report.Coverage.Files = append(p.report.Coverage.Files, artifact.Files...)
	}
	reconcileExplicitLanguages(p.report, p.langSet)
}

// formatLanguages maps artifact formats that are specific to one ecosystem to
// its language; such a format overrides any path- or flag-derived hint.
var formatLanguages = map[string]string{
	ingest.FormatGoJSON:  "go",
	ingest.FormatGoCover: "go",
	ingest.FormatJaCoCo:  "java",
}

// languageHint returns the format's own language, or hint when the format is
// used by several ecosystems.
func languageHint(format, hint string) string {
	return firstNonEmptyLanguage(formatLanguages[format], hint)
}

// defaultLanguage fills an unattributed language with hint, else with the
// language inferred from the source file path.
func defaultLanguage(language *string, hint, source string) {
	if *language == "" {
		*language = firstNonEmptyLanguage(hint, lang.InferSourceLanguage(source))
	}
}

// explicitIngestFailed records an explicitly named artifact that could not be parsed.
func (p *pipeline) explicitIngestFailed(file string, err error) {
	p.report.Messages = append(p.report.Messages, fmt.Sprintf("ingest %s: %v", file, err))
}

// reconcileExplicitLanguages registers every language seen in the ingested
// artifacts and, when exactly one is known, attributes unlabeled suites and
// files to it.
func reconcileExplicitLanguages(report *model.Report, langSet map[string]bool) {
	known := knownLanguages(report)
	if len(known) == 1 {
		for only := range known {
			adoptLanguage(report, only)
		}
	}
	for language := range known {
		langSet[language] = true
	}
}

// knownLanguages returns the set of languages already attributed in report.
func knownLanguages(report *model.Report) map[string]bool {
	known := map[string]bool{}
	for _, suite := range report.Test.Suites {
		if suite.Language != "" {
			known[suite.Language] = true
		}
	}
	for _, file := range report.Coverage.Files {
		if file.Language != "" {
			known[file.Language] = true
		}
	}
	return known
}

// adoptLanguage attributes every unlabeled suite and coverage file to language.
func adoptLanguage(report *model.Report, language string) {
	for i := range report.Test.Suites {
		if report.Test.Suites[i].Language == "" {
			report.Test.Suites[i].Language = language
		}
	}
	for i := range report.Coverage.Files {
		if report.Coverage.Files[i].Language == "" {
			report.Coverage.Files[i].Language = language
		}
	}
}

func artifactPathLanguage(path string) string {
	aliases := map[string]string{
		"python": "python", "py": "python",
		"typescript": "typescript", "javascript": "typescript", "js": "typescript",
		"go": "go", "golang": "go",
		"rust":   "rust",
		"csharp": "csharp", "dotnet": "csharp",
		"java": "java", "kotlin": "java",
	}
	normalized := filepath.ToSlash(filepath.Clean(path))
	for part := range strings.SplitSeq(normalized, "/") {
		if language := aliases[strings.ToLower(part)]; language != "" {
			return language
		}
	}
	return ""
}

func firstNonEmptyLanguage(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func testCaseCount(suites []model.TestSuite) int {
	total := 0
	for _, suite := range suites {
		total += len(suite.Cases)
	}
	return total
}

func hasTestFailure(suites []model.TestSuite) bool {
	for _, suite := range suites {
		for _, test := range suite.Cases {
			if test.Status == model.StatusFailed || test.Status == model.StatusError {
				return true
			}
		}
	}
	return false
}

func uniquePaths(paths []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		key := path
		if abs, err := filepath.Abs(path); err == nil {
			key = filepath.Clean(abs)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, path)
	}
	return out
}
