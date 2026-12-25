package ingest

import (
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// looksLikeLCOV reports whether data is an LCOV .info tracefile (jest, nyc,
// cargo-llvm-cov --lcov, etc.).
func looksLikeLCOV(data []byte) bool {
	head := sniffHead(data)
	return strings.HasPrefix(strings.TrimSpace(head), "TN:") ||
		strings.HasPrefix(strings.TrimSpace(head), "SF:") ||
		strings.Contains(head, "\nSF:")
}

// Record prefixes of the LCOV tracefile format.
const (
	lcovSourceFile  = "SF:"
	lcovLineData    = "DA:"
	lcovBranchData  = "BRDA:"
	lcovEndOfRecord = "end_of_record"
	// lcovBranchNotTaken marks a branch whose block was never executed.
	lcovBranchNotTaken = "-"
)

// ParseLCOV parses an LCOV tracefile. Records are delimited by "end_of_record".
// DA: lines carry per-line hit counts; BRDA: lines carry branch data.
func ParseLCOV(data []byte, language string) ([]model.FileCoverage, error) {
	parser := lcovParser{language: language}
	sc := newLineScanner(data)
	for sc.Scan() {
		parser.consumeLine(strings.TrimSpace(sc.Text()))
	}
	parser.endRecord()
	return parser.files, sc.Err()
}

// lcovParser tracks the record being read; current is nil between records and
// while skipping a record whose source file name is empty.
type lcovParser struct {
	language string
	files    []model.FileCoverage
	current  *model.FileCoverage
}

func (p *lcovParser) consumeLine(line string) {
	switch {
	case strings.HasPrefix(line, lcovSourceFile):
		p.startRecord(line[len(lcovSourceFile):])
	case p.current == nil:
		// Data outside a (named) record has no file to attach to.
	case strings.HasPrefix(line, lcovLineData):
		p.recordLine(strings.Split(line[len(lcovLineData):], ","))
	case strings.HasPrefix(line, lcovBranchData):
		p.recordBranch(strings.Split(line[len(lcovBranchData):], ","))
	case line == lcovEndOfRecord:
		p.endRecord()
	}
}

// startRecord closes any unterminated record and opens one for sourceFile.
func (p *lcovParser) startRecord(sourceFile string) {
	p.endRecord()
	if filename := normalizePath(sourceFile); filename != "" {
		p.current = &model.FileCoverage{Path: filename, Language: p.language}
	}
}

func (p *lcovParser) endRecord() {
	if p.current != nil {
		p.files = append(p.files, *p.current)
		p.current = nil
	}
}

// recordLine handles "DA:<line>,<hits>[,<checksum>]".
func (p *lcovParser) recordLine(fields []string) {
	if len(fields) < 2 {
		return
	}
	line, lineOK := parseNonNegativeInt(fields[0])
	hits, hitsOK := parseNonNegativeInt(fields[1])
	if !lineOK || line == 0 || !hitsOK {
		return
	}
	addLineHit(p.current, line, hits)
}

// recordBranch handles "BRDA:<line>,<block>,<branch>,<taken>".
func (p *lcovParser) recordBranch(fields []string) {
	if len(fields) < 4 {
		return
	}
	taken, valid := 0, fields[3] == lcovBranchNotTaken
	if !valid {
		taken, valid = parseNonNegativeInt(fields[3])
	}
	if !valid {
		return
	}
	p.current.Branches.Total++
	if taken > 0 {
		p.current.Branches.Covered++
	}
}
