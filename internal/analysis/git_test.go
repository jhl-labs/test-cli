package analysis

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// committedRepo creates a repository with one committed file and returns its
// symlink-resolved root and HEAD commit.
func committedRepo(t *testing.T) (string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "init", "-q")
	writeFile(t, filepath.Join(root, "a.go"), goBody)
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "c1")
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return root, strings.TrimSpace(string(out))
}

func TestGitSourceReportsHeadCommitOfCleanTree(t *testing.T) {
	root, head := committedRepo(t)
	source := GitSource(root, filepath.Join(root, "reports", "test"))
	if source == nil {
		t.Fatal("source = nil, want a commit")
	}
	if source.Commit != head || len(source.Commit) != 40 || source.Dirty {
		t.Fatalf("source = %+v, want commit %s and dirty=false", source, head)
	}
}

func TestGitSourceOmittedOutsideGitWorkTree(t *testing.T) {
	dir := t.TempDir()
	// Stop git from discovering a repository above the temp directory.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	if source := GitSource(dir, filepath.Join(dir, "out")); source != nil {
		t.Fatalf("source = %+v, want nil outside a Git work tree", source)
	}
	if source := GitSource("", ""); source != nil {
		t.Fatalf("source = %+v, want nil for an empty root", source)
	}
}

func TestGitSourceOmittedWithoutCommits(t *testing.T) {
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	writeFile(t, filepath.Join(root, "a.go"), goBody)
	if source := GitSource(root, ""); source != nil {
		t.Fatalf("source = %+v, want nil while HEAD names no commit", source)
	}
}

func TestGitSourceOmittedWhenGitCannotRun(t *testing.T) {
	root, _ := committedRepo(t)
	t.Setenv("PATH", t.TempDir())
	if source := GitSource(root, ""); source != nil {
		t.Fatalf("source = %+v, want nil when git is not installed", source)
	}
}

func TestGitSourceDirtyOnModifiedAndUntrackedFiles(t *testing.T) {
	root, head := committedRepo(t)
	writeFile(t, filepath.Join(root, "a.go"), goBody+"\n// edit\n")
	if source := GitSource(root, ""); source == nil || !source.Dirty || source.Commit != head {
		t.Fatalf("modified tracked file: source = %+v, want dirty at %s", source, head)
	}
	gitRun(t, root, "checkout", "-q", "--", "a.go")
	if source := GitSource(root, ""); source == nil || source.Dirty {
		t.Fatalf("restored tree: source = %+v, want clean", source)
	}
	writeFile(t, filepath.Join(root, "new.go"), goBody)
	if source := GitSource(root, ""); source == nil || !source.Dirty {
		t.Fatalf("untracked file: source = %+v, want dirty", source)
	}
}

func TestGitSourceIgnoresOwnOutputDirectory(t *testing.T) {
	root, _ := committedRepo(t)
	out := filepath.Join(root, "reports", "test")
	// The directory does not exist yet on a first run.
	if source := GitSource(root, out); source == nil || source.Dirty {
		t.Fatalf("before output exists: source = %+v, want clean", source)
	}
	if err := os.MkdirAll(filepath.Join(out, "raw", "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(out, "report.json"), "{}\n")
	writeFile(t, filepath.Join(out, "raw", "go", "coverage.out"), "mode: set\n")
	if source := GitSource(root, out); source == nil || source.Dirty {
		t.Fatalf("output directory made the tree dirty: %+v", source)
	}
	// Without the exclusion the same tree is dirty, so the check above is real.
	if source := GitSource(root, ""); source == nil || !source.Dirty {
		t.Fatalf("control: source = %+v, want dirty when nothing is excluded", source)
	}
	// Only the output directory is excluded, not its siblings.
	writeFile(t, filepath.Join(root, "reports", "notes.txt"), "x\n")
	if source := GitSource(root, out); source == nil || !source.Dirty {
		t.Fatalf("sibling of output directory: source = %+v, want dirty", source)
	}
}

func TestGitSourceFromSubdirectoryUsesWorkTreeHead(t *testing.T) {
	root, head := committedRepo(t)
	sub := filepath.Join(root, "svc")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(sub, "b.go"), goBody)
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "c2")
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = root
	out, _ := cmd.Output()
	head = strings.TrimSpace(string(out))
	// A change outside the analyzed subdirectory still dirties the work tree.
	writeFile(t, filepath.Join(root, "a.go"), goBody+"\n// edit\n")
	source := GitSource(sub, filepath.Join(sub, "reports"))
	if source == nil || source.Commit != head || !source.Dirty {
		t.Fatalf("source = %+v, want dirty at %s", source, head)
	}
}

// A repository's own configuration must not get a program executed: neither
// core.fsmonitor nor a content filter it defines for its own files.
func TestGitQueriesDoNotRunRepositoryConfiguredPrograms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is POSIX-only")
	}
	root, head := committedRepo(t)
	markers := t.TempDir()
	script := func(name string) (string, string) {
		marker := filepath.Join(markers, name+".ran")
		path := filepath.Join(markers, name+".sh")
		body := "#!/bin/sh\ntouch '" + marker + "'\ncat\n"
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return path, marker
	}
	fsmonitor, fsmonitorMarker := script("fsmonitor")
	filter, filterMarker := script("filter")
	hook, hookMarker := script("hook")

	writeFile(t, filepath.Join(root, ".gitattributes"), "*.go filter=repo\n")
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "attributes")
	head = func() string {
		cmd := exec.Command("git", "rev-parse", "HEAD")
		cmd.Dir = root
		out, _ := cmd.Output()
		return strings.TrimSpace(string(out))
	}()
	config := "\n[core]\n\tfsmonitor = " + fsmonitor + "\n\thooksPath = " + markers + "/hooks\n" +
		"[filter \"repo\"]\n\tclean = " + filter + "\n\tprocess = " + filter + "\n"
	f, err := os.OpenFile(filepath.Join(root, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(config); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.MkdirAll(filepath.Join(markers, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-index-change", "pre-commit", "post-checkout"} {
		data, _ := os.ReadFile(hook)
		if err := os.WriteFile(filepath.Join(markers, "hooks", name), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Same size, new mtime: git cannot trust the cached stat data and has to
	// re-read the file content, which is where a clean filter would run.
	later := time.Now().Add(5 * time.Second)
	writeFile(t, filepath.Join(root, "a.go"), goBody)
	if err := os.Chtimes(filepath.Join(root, "a.go"), later, later); err != nil {
		t.Fatal(err)
	}

	assertNoMarkers := func(step string) {
		t.Helper()
		for _, marker := range []string{fsmonitorMarker, filterMarker, hookMarker} {
			if _, err := os.Stat(marker); err == nil {
				t.Fatalf("%s executed a repository-configured program: %s exists", step, filepath.Base(marker))
			}
		}
	}

	source := GitSource(root, filepath.Join(root, "reports"))
	if source == nil || source.Commit != head {
		t.Fatalf("source = %+v, want commit %s", source, head)
	}
	if source.Dirty {
		t.Fatalf("unchanged content reported dirty: %+v", source)
	}
	assertNoMarkers("GitSource")

	if _, err := GitChangedLines(root, "HEAD"); err != nil {
		t.Fatal(err)
	}
	assertNoMarkers("GitChangedLines")

	_, stats, _ := scanProject(root)
	analyzeRisk(sampleRiskReport(), root, stats)
	assertNoMarkers("analyzeRisk")

	// Control: the fixture is live. Plain git, as an unhardened tool would run
	// it, executes the configured programs.
	plain := exec.Command("git", "status", "--porcelain")
	plain.Dir = root
	if out, err := plain.CombinedOutput(); err != nil {
		t.Logf("plain git status: %v\n%s", err, out)
	}
	if _, err := os.Stat(fsmonitorMarker); err != nil {
		t.Fatalf("control failed: plain git status did not run core.fsmonitor (%v); the test proves nothing", err)
	}
}

func TestGitOutputTimesOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is POSIX-only")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	previous := GitTimeout
	GitTimeout = 200 * time.Millisecond
	defer func() { GitTimeout = previous }()

	start := time.Now()
	_, err := gitOutput(t.TempDir(), "status")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want timeout", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
	if source := GitSource(t.TempDir(), ""); source != nil {
		t.Fatalf("source = %+v, want nil when git hangs", source)
	}
}

func TestGitOutputKeepsStderrOutOfData(t *testing.T) {
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	out, err := gitOutput(root, "rev-parse", "--verify", "HEAD^{commit}")
	if err == nil || len(out) != 0 || strings.TrimSpace(err.Error()) == "" {
		t.Fatalf("out=%q err=%v, want empty output and a descriptive error", out, err)
	}
}
