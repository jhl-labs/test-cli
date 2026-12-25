package runner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/lang"
)

// adapterArtifacts is the current evidence located for one language.
type adapterArtifacts struct {
	tests    []string
	coverage []string
	// commandFailures describes each test command that exited unsuccessfully.
	commandFailures []string
}

// produceArtifacts runs the adapter's commands (unless NoRun) and returns the
// artifacts that count as evidence for this run.
func (p *pipeline) produceArtifacts(ctx context.Context, a *lang.Adapter, rawDir string) (adapterArtifacts, error) {
	root := p.opts.Root
	excluded := reportOutputExclusion(root, p.opts.OutDir)
	if p.opts.NoRun {
		return adapterArtifacts{
			tests:    lang.FindArtifacts(a.TestGlobs, rawDir, root, excluded),
			coverage: lang.FindArtifacts(a.CovGlobs, rawDir, root, excluded),
		}, nil
	}
	// Some ecosystems (notably Maven, Gradle, and nextest) emit into the
	// project build tree. Snapshot those fallback artifacts so a failed
	// command cannot make an old report look like current evidence.
	emptyRaw := filepath.Join(rawDir, ".test-cli-empty")
	previousTests := snapshotArtifacts(lang.FindArtifacts(a.TestGlobs, emptyRaw, root, excluded))
	previousCoverage := snapshotArtifacts(lang.FindArtifacts(a.CovGlobs, emptyRaw, root, excluded))

	failures := p.runCommands(ctx, a, rawDir)
	if err := ctx.Err(); err != nil {
		// Partial artifacts from a cancelled command are not evidence.
		return adapterArtifacts{}, fmt.Errorf("run interrupted: %w", err)
	}
	return adapterArtifacts{
		tests:           currentArtifacts(lang.FindArtifacts(a.TestGlobs, rawDir, root, excluded), rawDir, previousTests),
		coverage:        currentArtifacts(lang.FindArtifacts(a.CovGlobs, rawDir, root, excluded), rawDir, previousCoverage),
		commandFailures: failures,
	}, nil
}

type artifactFingerprint struct {
	Size       int64
	ModifiedNs int64
	SHA256     [sha256.Size]byte
}

func snapshotArtifacts(paths []string) map[string]artifactFingerprint {
	out := make(map[string]artifactFingerprint, len(paths))
	for _, path := range paths {
		fingerprint, err := fingerprintArtifact(path)
		if err != nil {
			continue
		}
		out[canonicalPath(path)] = fingerprint
	}
	return out
}

func currentArtifacts(paths []string, rawDir string, previous map[string]artifactFingerprint) []string {
	current := make([]string, 0, len(paths))
	for _, path := range paths {
		if pathWithin(path, rawDir) {
			current = append(current, path)
			continue
		}
		before, existed := previous[canonicalPath(path)]
		after, err := fingerprintArtifact(path)
		if err == nil && (!existed || after != before) {
			current = append(current, path)
		}
	}
	return current
}

func fingerprintArtifact(path string) (artifactFingerprint, error) {
	info, err := os.Stat(path)
	if err != nil {
		return artifactFingerprint{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return artifactFingerprint{}, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return artifactFingerprint{}, err
	}
	var sum [sha256.Size]byte
	copy(sum[:], hash.Sum(nil))
	return artifactFingerprint{Size: info.Size(), ModifiedNs: info.ModTime().UnixNano(), SHA256: sum}, nil
}

func canonicalPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(abs)
}

func pathWithin(path, dir string) bool {
	rel, err := filepath.Rel(canonicalPath(dir), canonicalPath(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
