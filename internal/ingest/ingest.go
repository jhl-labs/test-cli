// Package ingest converts native test and coverage artifacts (JUnit XML, go
// test -json, Cobertura, LCOV, JaCoCo, Go coverage profiles) into the
// normalized model. Format detection is content-based ("sniffing") so callers
// do not need to know which tool produced a file.
package ingest

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// TestFormat and CoverageFormat enumerate the artifact kinds we recognize.
const (
	FormatUnknown   = "unknown"
	FormatJUnit     = "junit"
	FormatGoJSON    = "go-json"
	FormatCobertura = "cobertura"
	FormatLCOV      = "lcov"
	FormatJaCoCo    = "jacoco"
	FormatGoCover   = "go-cover"
)

// DetectTestFormat sniffs a test-result artifact's format from its content.
func DetectTestFormat(data []byte) string {
	switch {
	case looksLikeGoJSON(data):
		return FormatGoJSON
	case looksLikeJUnit(data):
		return FormatJUnit
	default:
		return FormatUnknown
	}
}

// DetectCoverageFormat sniffs a coverage artifact's format from its content.
func DetectCoverageFormat(data []byte) string {
	switch {
	case looksLikeGoCover(data):
		return FormatGoCover
	case looksLikeJaCoCo(data):
		return FormatJaCoCo
	case looksLikeCobertura(data):
		return FormatCobertura
	case looksLikeLCOV(data):
		return FormatLCOV
	default:
		return FormatUnknown
	}
}

// LoadTests reads a test artifact file and returns normalized suites. The
// language hint is attached to suites where the format does not carry one.
func LoadTests(path, language string) ([]model.TestSuite, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, FormatUnknown, err
	}
	format := DetectTestFormat(data)
	switch format {
	case FormatGoJSON:
		suites, err := ParseGoJSON(data)
		return suites, format, err
	case FormatJUnit:
		suites, err := ParseJUnit(data, language)
		return suites, format, err
	default:
		return nil, FormatUnknown, fmt.Errorf("unrecognized test report format: %s", path)
	}
}

// CoverageArtifact is one parsed coverage file plus the format-level metadata
// needed to line its paths up with the repository.
type CoverageArtifact struct {
	Files  []model.FileCoverage
	Format string
	// SourceRoots are the base directories that file paths may be relative to
	// (Cobertura <sources>). Empty for formats without the concept.
	SourceRoots []string
}

// LoadCoverage reads a coverage artifact file and returns normalized per-file
// coverage.
func LoadCoverage(path, language string) ([]model.FileCoverage, string, error) {
	artifact, err := LoadCoverageArtifact(path, language)
	return artifact.Files, artifact.Format, err
}

// LoadCoverageArtifact is LoadCoverage plus format metadata such as Cobertura
// source roots.
func LoadCoverageArtifact(path, language string) (CoverageArtifact, error) {
	artifact := CoverageArtifact{Format: FormatUnknown}
	data, err := os.ReadFile(path)
	if err != nil {
		return artifact, err
	}
	artifact.Format = DetectCoverageFormat(data)
	switch artifact.Format {
	case FormatGoCover:
		artifact.Files, err = ParseGoCover(data, language)
	case FormatJaCoCo:
		artifact.Files, err = ParseJaCoCo(data, language)
	case FormatCobertura:
		artifact.Files, artifact.SourceRoots, err = parseCobertura(data, language)
	case FormatLCOV:
		artifact.Files, err = ParseLCOV(data, language)
	default:
		err = fmt.Errorf("unrecognized coverage format: %s", path)
	}
	return artifact, err
}

// --- shared helpers ---

func sniffHead(data []byte) string {
	const n = 4096
	if len(data) > n {
		data = data[:n]
	}
	return string(data)
}

func parseNonNegativeInt(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n >= 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// normalizePath canonicalizes a file path to forward slashes and trims common
// prefixes so coverage paths line up with repository-relative source paths.
func normalizePath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	return p
}
