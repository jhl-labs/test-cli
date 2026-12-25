package analysis

import (
	"cmp"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// maxSourceBytes bounds a source file read for lexical analysis.
const maxSourceBytes = 2 * 1024 * 1024

// branchComplexityWeight is how many lines one decision point counts for in
// the complexity ranking signal.
const branchComplexityWeight = 3

const rustInlineTestMarker = "#[cfg(test)]"

// sourceFileStat carries the per-file evidence collected during the single
// scanProject walk that risk analysis combines with git churn and coverage.
type sourceFileStat struct {
	Path       string // slash-separated, relative to root
	Language   string
	Lines      int
	Branches   int
	Complexity int // Lines + 3*Branches
	// Rust keeps unit tests inline behind #[cfg(test)]; these fields let the
	// mapping treat such a source file as self-tested.
	InlineTests      bool
	InlineAssertions int
	InlineTestFuncs  int
}

// projectIndex lists what the scanProject walk saw, for mapping coverage
// paths back onto files under the root.
type projectIndex struct {
	files   []string // every scanned source and test file, relative to root
	goMods  []string // directories (relative to root, "." for root) holding a go.mod
	rootAbs string   // symlink-resolved root
}

type languageCounts struct{ sourceFiles, testFiles, sourceLines, testLines int }

// projectScan accumulates the results of one walk over a project root.
type projectScan struct {
	root      string
	index     *projectIndex
	static    model.StaticAnalysis
	stats     []sourceFileStat
	testStats []testFileStat
	byLang    map[string]*languageCounts
}

func scanProject(root string) (model.StaticAnalysis, []sourceFileStat, bool) {
	out, stats, _, ok := scanProjectIndex(root)
	return out, stats, ok
}

func scanProjectIndex(root string) (model.StaticAnalysis, []sourceFileStat, projectIndex, bool) {
	var index projectIndex
	out, stats, ok := scanProjectInto(root, &index)
	return out, stats, index, ok
}

func scanProjectInto(root string, index *projectIndex) (model.StaticAnalysis, []sourceFileStat, bool) {
	resolvedRoot, ok := resolveScanRoot(root)
	if !ok {
		return model.StaticAnalysis{}, nil, false
	}
	index.rootAbs = resolvedRoot
	scan := &projectScan{root: resolvedRoot, index: index, byLang: map[string]*languageCounts{}}
	_ = filepath.WalkDir(resolvedRoot, scan.visit)
	scan.finish()
	return scan.static, scan.stats, true
}

// resolveScanRoot returns the symlink-resolved root when it names a readable
// directory.
func resolveScanRoot(root string) (string, bool) {
	if root == "" {
		return "", false
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	return resolved, true
}

// visit is the WalkDir callback. Unreadable entries are skipped rather than
// failing the scan: static evidence is best effort.
func (s *projectScan) visit(path string, entry fs.DirEntry, walkErr error) error {
	if walkErr != nil {
		return nil
	}
	if entry.IsDir() {
		return s.enterDir(path, entry.Name())
	}
	if entry.Name() == "go.mod" && entry.Type().IsRegular() {
		s.recordGoMod(path)
		return nil
	}
	language := sourceLanguage(entry.Name())
	if language == "" {
		return nil
	}
	if data, ok := readScannableSource(path, entry); ok {
		s.addFile(path, language, data)
	}
	return nil
}

func (s *projectScan) enterDir(path, name string) error {
	if path != s.root && ignoredDir(name) {
		return filepath.SkipDir
	}
	return nil
}

func (s *projectScan) recordGoMod(path string) {
	if dir, err := filepath.Rel(s.root, filepath.Dir(path)); err == nil {
		s.index.goMods = append(s.index.goMods, filepath.ToSlash(dir))
	}
}

// readScannableSource reads a regular, size-bounded text file. Symlinks are
// not followed and binary content is rejected.
func readScannableSource(path string, entry fs.DirEntry) ([]byte, bool) {
	if entry.Type()&os.ModeSymlink != 0 {
		return nil, false
	}
	info, err := entry.Info()
	if err != nil || info.Size() > maxSourceBytes {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.IndexByte(string(data), 0) >= 0 {
		return nil, false
	}
	return data, true
}

func (s *projectScan) addFile(path, language string, data []byte) {
	rel, err := filepath.Rel(s.root, path)
	if err != nil {
		rel = path
	}
	file := scannedFile{Path: filepath.ToSlash(rel), Language: language, Data: data, Lines: countLOC(data)}
	s.index.files = append(s.index.files, file.Path)
	counts := s.byLang[language]
	if counts == nil {
		counts = &languageCounts{}
		s.byLang[language] = counts
	}
	if isTestFile(file.Path, language) {
		counts.testFiles++
		counts.testLines += file.Lines
		s.addTestFile(file)
		return
	}
	counts.sourceFiles++
	counts.sourceLines += file.Lines
	s.addSourceFile(file)
}

func (s *projectScan) addTestFile(file scannedFile) {
	scanTestSmells(&s.static, file)
	asserts, funcs := countTestSignals(file.Data, file.Language)
	s.testStats = append(s.testStats, testFileStat{Path: file.Path, Language: file.Language, Assertions: asserts, TestFuncs: funcs, imports: importRefs(file.Data)})
}

func (s *projectScan) addSourceFile(file scannedFile) {
	branches := countBranches(file.Data, file.Language)
	stat := sourceFileStat{Path: file.Path, Language: file.Language, Lines: file.Lines, Branches: branches, Complexity: file.Lines + branchComplexityWeight*branches}
	if file.Language == langRust && strings.Contains(string(file.Data), rustInlineTestMarker) {
		stat.InlineTests = true
		stat.InlineAssertions, stat.InlineTestFuncs = countTestSignals(file.Data, file.Language)
	}
	s.stats = append(s.stats, stat)
}

// finish derives the inventory, test mappings, and deterministic ordering
// once every file has been visited.
func (s *projectScan) finish() {
	out := &s.static
	for _, language := range sortedKeys(s.byLang) {
		c := s.byLang[language]
		out.SourceFiles += c.sourceFiles
		out.TestFiles += c.testFiles
		out.SourceLines += c.sourceLines
		out.TestLines += c.testLines
		out.Inventory = append(out.Inventory, model.LanguageInventory{Language: language, SourceFiles: c.sourceFiles, TestFiles: c.testFiles, SourceLines: c.sourceLines, TestLines: c.testLines})
	}
	if out.SourceLines > 0 {
		out.TestToSourceRatio = math.Round(float64(out.TestLines)/float64(out.SourceLines)*100) / 100
	}
	sort.SliceStable(s.stats, func(i, j int) bool { return s.stats[i].Path < s.stats[j].Path })
	out.TestMappings, out.UnmappedSources = buildTestMappings(s.root, s.stats, s.testStats)
	sort.SliceStable(out.Smells, func(i, j int) bool { return smellBefore(out.Smells[i], out.Smells[j]) })
}

func smellBefore(a, b model.StaticSmell) bool {
	if a.Path != b.Path {
		return a.Path < b.Path
	}
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Rule < b.Rule
}

// sortedKeys returns the keys of a map in ascending order.
func sortedKeys[K cmp.Ordered, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
