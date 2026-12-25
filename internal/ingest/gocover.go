package ingest

import (
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// A coverage block cannot legitimately span more lines than the largest
// source file test-cli will read for analysis/heatmaps. Bounding expansion
// prevents a corrupt profile from allocating an attacker-controlled map.
const maxExpandedCoverageLines = 2 * 1024 * 1024

// looksLikeGoCover reports whether data is a Go coverage profile (the output of
// `go test -coverprofile`). The first line is always a mode header.
func looksLikeGoCover(data []byte) bool {
	head := sniffHead(data)
	return strings.HasPrefix(head, "mode: set") ||
		strings.HasPrefix(head, "mode: count") ||
		strings.HasPrefix(head, "mode: atomic")
}

// ParseGoCover parses a Go coverage profile. Each entry covers a block:
//
//	file.go:startLine.col,endLine.col numStatements count
//
// We expand blocks to per-line hit counts (max count wins for overlaps).
func ParseGoCover(data []byte, language string) ([]model.FileCoverage, error) {
	profile := goCoverProfile{hits: map[string]map[int]int{}}
	sc := newLineScanner(data)
	for sc.Scan() {
		if block, ok := parseGoCoverBlock(strings.TrimSpace(sc.Text())); ok {
			profile.add(block)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return profile.files(language), nil
}

// goCoverBlock is one valid profile entry: an executed-count for a line range.
type goCoverBlock struct {
	file               string
	startLine, endLine int
	count              int
}

// parseGoCoverBlock parses "file:range stmts count". The mode header, blank
// lines and malformed or statement-less entries are reported as !ok.
func parseGoCoverBlock(line string) (goCoverBlock, bool) {
	colon := strings.LastIndexByte(line, ':')
	if colon < 0 || normalizePath(line[:colon]) == "" {
		return goCoverBlock{}, false
	}
	rest := strings.Fields(line[colon+1:])
	if len(rest) != 3 {
		return goCoverBlock{}, false
	}
	statements, statementsOK := parseNonNegativeInt(rest[1])
	count, countOK := parseNonNegativeInt(rest[2])
	if !statementsOK || statements == 0 || !countOK {
		return goCoverBlock{}, false
	}
	startLine, endLine, ok := parseGoCoverRange(rest[0])
	return goCoverBlock{file: line[:colon], startLine: startLine, endLine: endLine, count: count}, ok
}

// parseGoCoverRange parses "startLine.col,endLine.col" and rejects ranges that
// are inverted, start at line 0, or are too large to expand safely.
func parseGoCoverRange(rangePart string) (startLine, endLine int, ok bool) {
	start, end, found := strings.Cut(rangePart, ",")
	if !found {
		return 0, 0, false
	}
	startLine, startOK := goCoverPositionLine(start)
	endLine, endOK := goCoverPositionLine(end)
	if !startOK || !endOK || startLine == 0 || endLine < startLine {
		return 0, 0, false
	}
	return startLine, endLine, endLine-startLine < maxExpandedCoverageLines
}

// goCoverPositionLine returns the line of a "line.col" position.
func goCoverPositionLine(position string) (int, bool) {
	line, _, _ := strings.Cut(position, ".")
	return parseNonNegativeInt(line)
}

// goCoverProfile holds per-line hit counts for each file in first-seen order.
type goCoverProfile struct {
	hits  map[string]map[int]int // file -> line -> hits
	order []string
}

// add expands a block to its lines, keeping the highest count per line.
func (p *goCoverProfile) add(block goCoverBlock) {
	lines, ok := p.hits[block.file]
	if !ok {
		lines = map[int]int{}
		p.hits[block.file] = lines
		p.order = append(p.order, block.file)
	}
	// The loop tests for the last line before incrementing so that a range
	// ending at the maximum int cannot overflow.
	for line := block.startLine; ; line++ {
		if existing, seen := lines[line]; !seen || block.count > existing {
			lines[line] = block.count
		}
		if line == block.endLine {
			return
		}
	}
}

func (p *goCoverProfile) files(language string) []model.FileCoverage {
	var out []model.FileCoverage
	for _, file := range p.order {
		lineHits := p.hits[file]
		fc := model.FileCoverage{Path: normalizePath(file), Language: language}
		lines := make([]int, 0, len(lineHits))
		for line := range lineHits {
			lines = append(lines, line)
		}
		sort.Ints(lines)
		for _, line := range lines {
			addLineHit(&fc, line, lineHits[line])
		}
		out = append(out, fc)
	}
	return out
}
