package analysis

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

const maxStaticSmells = 200

// largeTestFileLines is the non-empty line count from which a test file is
// reported as hard to own and diagnose.
const largeTestFileLines = 1000

// Static smell rule keys, shared with scoring and findings.
const ruleFocusedTest = "focused-test"
const ruleDisabledTest = "disabled-test"
const ruleHardWait = "hard-wait"
const ruleLargeTestFile = "large-test-file"

// scannedFile is one readable source or test file seen by the project walk.
type scannedFile struct {
	Path     string // slash-separated, relative to root
	Language string
	Data     []byte
	Lines    int // non-empty lines
}

// quoteState tracks string-literal context across the lines of one file so
// keywords and markers inside (possibly multi-line) literals are not counted.
type quoteState struct {
	quote   rune
	escaped bool
}

// strip returns line with quoted literal content removed; each literal
// boundary leaves a single space.
func (s *quoteState) strip(line string) string {
	var b strings.Builder
	for _, r := range line {
		if out, keep := s.next(r); keep {
			b.WriteRune(out)
		}
	}
	return b.String()
}

func (s *quoteState) next(r rune) (rune, bool) {
	if s.quote == 0 {
		if r == '\'' || r == '"' || r == '`' {
			s.quote = r
			return ' ', true
		}
		return r, true
	}
	switch {
	case s.escaped:
		s.escaped = false
	case r == '\\' && s.quote != '`':
		s.escaped = true
	case r == s.quote:
		s.quote = 0
		return ' ', true
	}
	return 0, false
}

// forEachCodeLine calls visit with the 1-based number and literal-stripped
// text of every line that is neither blank nor a whole-line comment.
func forEachCodeLine(data []byte, language string, visit func(lineNo int, code string)) {
	hashComments := languageProfiles[language].hashComments
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	var quotes quoteState
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || hasAnyPrefix(line, "//", "/*", "*") || (hashComments && strings.HasPrefix(line, "#")) {
			continue
		}
		visit(lineNo, quotes.strip(line))
	}
}

// countBranches approximates decision-point density with per-language branch
// keywords counted on non-comment, non-literal text. It is a ranking signal
// for risk analysis, not a strict cyclomatic complexity metric.
func countBranches(data []byte, language string) int {
	keywords := map[string]bool{"if": true, "for": true, "case": true}
	for _, keyword := range languageProfiles[language].branchKeywords {
		keywords[keyword] = true
	}
	count := 0
	forEachCodeLine(data, language, func(_ int, code string) {
		count += strings.Count(code, "&&") + strings.Count(code, "||")
		for _, word := range strings.FieldsFunc(code, notIdentifierRune) {
			if keywords[word] {
				count++
			}
		}
	})
	return count
}

func notIdentifierRune(r rune) bool {
	switch {
	case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z', '0' <= r && r <= '9', r == '_':
		return false
	}
	return true
}

func countLOC(data []byte) int {
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	count := 0
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			count++
		}
	}
	return count
}

func scanTestSmells(out *model.StaticAnalysis, file scannedFile) {
	if file.Lines >= largeTestFileLines {
		appendSmell(out, model.StaticSmell{Rule: ruleLargeTestFile, Severity: severityLow, Path: file.Path, Line: 1, Message: fmt.Sprintf("test file has %d non-empty lines", file.Lines)})
	}
	conditionalDisabledLines := map[int]bool{}
	if file.Language == langGo {
		conditionalDisabledLines = conditionalGoSkipLines(file.Data)
	}
	profile := languageProfiles[file.Language]
	forEachCodeLine(file.Data, file.Language, func(lineNo int, code string) {
		if containsAny(code, profile.focusedMarkers...) {
			appendSmell(out, model.StaticSmell{Rule: ruleFocusedTest, Severity: severityHigh, Path: file.Path, Line: lineNo, Message: "focused test marker can exclude the rest of the suite"})
		}
		if disabledTestLine(code, file.Language) && !conditionalDisabledLines[lineNo] {
			appendSmell(out, model.StaticSmell{Rule: ruleDisabledTest, Severity: severityMedium, Path: file.Path, Line: lineNo, Message: "disabled or skipped test marker"})
		}
		if hardWaitLine(code, file.Language) {
			appendSmell(out, model.StaticSmell{Rule: ruleHardWait, Severity: severityMedium, Path: file.Path, Line: lineNo, Message: "fixed sleep/delay can make tests slow or timing-sensitive"})
		}
	})
}

// conditionalGoSkipLines uses Go's parser to distinguish an environment- or
// capability-guarded t.Skip from an unconditional disabled test. The portable
// smell rule remains lexical for other languages, but valid Go source gives us
// enough structure to avoid penalizing normal cross-platform test guards.
func conditionalGoSkipLines(data []byte) map[int]bool {
	out := map[int]bool{}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "test.go", data, 0)
	if err != nil {
		return out
	}
	var parents []ast.Node
	ast.Inspect(file, func(node ast.Node) bool {
		if node == nil {
			parents = parents[:max(len(parents)-1, 0)]
			return true
		}
		if call, ok := node.(*ast.CallExpr); ok && isSkipCall(call) && hasConditionalNode(parents) {
			out[fset.Position(call.Pos()).Line] = true
		}
		parents = append(parents, node)
		return true
	})
	return out
}

func isSkipCall(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	name := selector.Sel.Name
	return name == "Skip" || name == "Skipf" || name == "SkipNow"
}

func hasConditionalNode(nodes []ast.Node) bool {
	for _, node := range nodes {
		switch node.(type) {
		case *ast.IfStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.ForStmt, *ast.RangeStmt:
			return true
		}
	}
	return false
}

func disabledTestLine(line, language string) bool {
	return containsAny(line, languageProfiles[language].disabledMarkers...)
}

func hardWaitLine(line, language string) bool {
	return containsAny(line, languageProfiles[language].hardWaitMarkers...)
}

func appendSmell(out *model.StaticAnalysis, smell model.StaticSmell) {
	if len(out.Smells) < maxStaticSmells {
		out.Smells = append(out.Smells, smell)
	}
}
