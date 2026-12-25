package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
	"github.com/jhl-labs/test-cli/internal/report"
)

const outputDirPerm = 0o755

// renderTarget describes which report formats to write and where.
type renderTarget struct {
	formats []string
	outDir  string
	// root is the directory "wrote" paths are reported relative to; it is also
	// the trusted source root handed to the renderers.
	root string
}

// renderAll writes every requested format and prints a stdout summary when
// requested (or when no file formats are given).
func renderAll(rep *model.Report, target renderTarget, stdout, stderr io.Writer) int {
	if err := os.MkdirAll(target.outDir, outputDirPerm); err != nil {
		return runFailure(stderr, err)
	}
	printStdout := false
	wroteAny := false
	for _, f := range target.formats {
		f = strings.TrimSpace(f)
		switch f {
		case "":
			continue
		case report.FormatStdout:
			printStdout = true
			continue
		}
		paths, err := report.Write(rep, f, target.outDir, target.root)
		if err != nil {
			return runFailure(stderr, fmt.Errorf("render %s: %w", f, err))
		}
		wroteAny = true
		logWrittenPaths(stderr, target.root, paths)
	}
	if printStdout || !wroteAny {
		report.WriteStdout(rep, stdout)
	}
	return ExitOK
}

// logWrittenPaths reports each written file, relative to root when possible.
func logWrittenPaths(stderr io.Writer, root string, paths []string) {
	for _, p := range paths {
		if rel, err := filepath.Rel(root, p); err == nil {
			p = rel
		}
		fmt.Fprintf(stderr, "wrote %s\n", p)
	}
}
