// Package ingest converts native test and coverage artifacts (JUnit XML, go
// test -json, Cobertura, LCOV, JaCoCo, Go coverage profiles) into the
// normalized model. Format detection is content-based ("sniffing") so callers
// do not need to know which tool produced a file.
package ingest

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Artifact formats recognized by DetectTestFormat and DetectCoverageFormat.
const (
	// FormatUnknown is reported when the content matches no known format.
	FormatUnknown = "unknown"
	// FormatJUnit is JUnit-style XML test results.
	FormatJUnit = "junit"
	// FormatGoJSON is the event stream of `go test -json`.
	FormatGoJSON = "go-json"
	// FormatCobertura is Cobertura XML coverage.
	FormatCobertura = "cobertura"
	// FormatLCOV is an LCOV .info coverage tracefile.
	FormatLCOV = "lcov"
	// FormatJaCoCo is JaCoCo XML coverage.
	FormatJaCoCo = "jacoco"
	// FormatGoCover is a Go coverage profile (`go test -coverprofile`).
	FormatGoCover = "go-cover"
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

// Line-oriented artifacts are scanned with a buffer large enough for long
// captured-output lines; anything longer is reported as a scanner error.
const (
	scanInitialBuffer = 64 * 1024
	scanMaxLineBytes  = 4 * 1024 * 1024
	sniffBytes        = 4096
)

// newLineScanner returns a line scanner over data with the shared line limit.
func newLineScanner(data []byte) *bufio.Scanner {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, scanInitialBuffer), scanMaxLineBytes)
	return sc
}

// addLineHit records one executable line and keeps the file's line metric in
// step with its per-line evidence.
func addLineHit(fc *model.FileCoverage, line, hits int) {
	fc.LineHits = append(fc.LineHits, model.LineHit{Line: line, Hits: hits})
	fc.Lines.Total++
	if hits > 0 {
		fc.Lines.Covered++
	}
}

// sniffHead returns the leading bytes used for content-based format detection.
func sniffHead(data []byte) string {
	if len(data) > sniffBytes {
		data = data[:sniffBytes]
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
	return model.NormalizeCoveragePath(p)
}
