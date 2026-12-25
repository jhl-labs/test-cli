package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/jhl-labs/test-cli/internal/config"
	"github.com/jhl-labs/test-cli/internal/lang"
)

// detectEntry is one language row of the detect output (and its JSON shape).
type detectEntry struct {
	Language string   `json:"language"`
	Title    string   `json:"title"`
	Detected bool     `json:"detected"`
	Tool     string   `json:"tool,omitempty"`
	Ready    bool     `json:"ready"`
	Issues   []string `json:"issues,omitempty"`
}

// runDetect reports which supported languages apply to the target and whether
// their toolchains are ready. It never fails on a missing toolchain.
func runDetect(args []string, stdout, stderr io.Writer) int {
	command := projectCommand{name: "detect", switchName: "json", switchUsage: "emit machine-readable JSON", inspect: detect}
	return command.run(args, stdout, stderr)
}

// detect prints the detection result as text, or as JSON when the --json
// switch is enabled.
func detect(p projectInvocation) int {
	entries := detectLanguages(p.root, p.cfg)
	if p.enabled {
		enc := json.NewEncoder(p.stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"root": p.root, "languages": entries})
		return ExitOK
	}
	printDetection(p.stdout, p.root, entries)
	return ExitOK
}

func detectLanguages(root string, cfg config.Config) []detectEntry {
	var entries []detectEntry
	for _, a := range lang.Registry {
		e := detectEntry{Language: a.Name, Title: a.Title, Detected: languageInUse(a, root, cfg)}
		if e.Detected {
			state := inspectToolchain(root, a, cfg.Commands[a.Name])
			e.Tool, e.Ready, e.Issues = state.Tool, state.Ready, state.Missing
		}
		entries = append(entries, e)
	}
	return entries
}

func printDetection(stdout io.Writer, root string, entries []detectEntry) {
	fmt.Fprintf(stdout, "root: %s\n\n", root)
	detectedAny := false
	for _, e := range entries {
		detectedAny = detectedAny || e.Detected
		mark, status := e.summary()
		fmt.Fprintf(stdout, "  %s %-22s %s\n", mark, e.Title, status)
	}
	if !detectedAny {
		fmt.Fprintln(stdout, "\nNo supported languages detected.")
	}
}

// summary returns the status mark and text shown for the entry.
func (e detectEntry) summary() (mark, status string) {
	switch {
	case !e.Detected:
		return "—", "not detected"
	case e.Ready:
		return "✓", "ready (" + e.Tool + ")"
	}
	return "!", "detected, missing " + strings.Join(e.Issues, "; ")
}
