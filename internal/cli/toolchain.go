package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jhl-labs/test-cli/internal/lang"
)

const capabilityProbeTimeout = 30 * time.Second

// toolchainState is the outcome of probing one language's toolchain.
type toolchainState struct {
	Ready   bool
	Tool    string
	Version string
	Missing []string
}

// inspectToolchain runs every capability probe of the language (or of its
// configured command override) and summarizes what is available and missing.
func inspectToolchain(root string, a *lang.Adapter, override [][]string) toolchainState {
	probes := a.CapabilityProbes(root)
	if len(override) > 0 {
		probes = configuredCommandProbes(override, root)
	}
	state := toolchainState{}
	if len(probes) == 0 {
		state.Missing = []string{"no executable command configured"}
		return state
	}
	labels := make([]string, 0, len(probes))
	for _, probe := range probes {
		labels = append(labels, probe.Label)
		out, err := executeCapabilityProbe(root, probe)
		if err != nil {
			detail := diagnosticLine(out)
			if detail == "" {
				detail = err.Error()
			}
			state.Missing = append(state.Missing, probe.Label+" ("+detail+")")
			continue
		}
		if state.Version == "" {
			state.Version = informativeLine(out)
		}
	}
	state.Tool = strings.Join(labels, ", ")
	state.Ready = len(probes) > 0 && len(state.Missing) == 0
	return state
}

// configuredCommandProbes builds one executable-presence probe per distinct
// executable used by the configured command overrides.
func configuredCommandProbes(commands [][]string, root string) []lang.Probe {
	seen := map[string]bool{}
	var probes []lang.Probe
	for _, argv := range commands {
		rendered := (lang.Command{Args: argv}).Render(filepath.Join(root, ".test-cli-doctor"), root)
		if len(rendered) == 0 || strings.TrimSpace(rendered[0]) == "" || seen[rendered[0]] {
			continue
		}
		seen[rendered[0]] = true
		probes = append(probes, lang.Probe{Label: "configured command " + rendered[0], Args: []string{rendered[0]}, ExecutableOnly: true})
	}
	return probes
}

// executeCapabilityProbe runs a single probe and returns its output. A probe
// is a config-file check, an executable lookup, or a command whose output must
// mention the required capability.
func executeCapabilityProbe(root string, probe lang.Probe) (string, error) {
	if len(probe.Files) > 0 {
		return executeFileCapabilityProbe(root, probe)
	}
	if len(probe.Args) == 0 {
		return "", fmt.Errorf("empty capability probe")
	}
	if probe.ExecutableOnly {
		_, err := resolveExecutable(root, probe.Args[0])
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), capabilityProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, probe.Args[0], probe.Args[1:]...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("timed out after %s", capabilityProbeTimeout)
	}
	if err != nil {
		return string(out), err
	}
	if probe.Contains != "" && !strings.Contains(string(out), probe.Contains) {
		return string(out), fmt.Errorf("required capability %q not reported", probe.Contains)
	}
	return string(out), nil
}

// executeFileCapabilityProbe looks for the required capability in the first
// matching regular configuration file and returns that file's base name.
func executeFileCapabilityProbe(root string, probe lang.Probe) (string, error) {
	matched := false
	for _, pattern := range probe.Files {
		matches, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		for _, path := range matches {
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			matched = true
			data, err := os.ReadFile(path)
			if err == nil && (probe.Contains == "" || strings.Contains(string(data), probe.Contains)) {
				return filepath.Base(path), nil
			}
		}
	}
	if !matched {
		return "", fmt.Errorf("configuration file not found")
	}
	return "", fmt.Errorf("required capability %q not configured", probe.Contains)
}

// resolveExecutable locates an executable given as an absolute path, a path
// relative to root, or a bare name resolved through PATH.
func resolveExecutable(root, name string) (string, error) {
	if filepath.IsAbs(name) {
		if info, err := os.Stat(name); err == nil && usableExecutable(info) {
			return name, nil
		}
		return "", fmt.Errorf("executable %q not found", name)
	}
	if strings.ContainsAny(name, `/\\`) {
		candidate := filepath.Join(root, filepath.FromSlash(name))
		if info, err := os.Stat(candidate); err == nil && usableExecutable(info) {
			return candidate, nil
		}
		return "", fmt.Errorf("executable %q not found", name)
	}
	return exec.LookPath(name)
}

// usableExecutable reports whether info describes a regular file that can be
// executed (the permission bits are not meaningful on Windows).
func usableExecutable(info os.FileInfo) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0
}

// readinessText renders a toolchain state for the doctor output.
func readinessText(state toolchainState) string {
	if !state.Ready {
		if len(state.Missing) == 0 {
			return "unavailable"
		}
		return "unavailable (" + strings.Join(state.Missing, "; ") + ")"
	}
	if state.Version != "" {
		return state.Tool + " — " + state.Version
	}
	return state.Tool + " ready"
}

// informativeLine returns the first line that is neither blank nor a rule made
// of dashes or equals signs.
func informativeLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.Trim(line, "-=") == "" {
			continue
		}
		return line
	}
	return ""
}

// diagnosticLine picks the line of probe output that best explains a failure,
// preferring well-known "missing" markers over the first informative line.
func diagnosticLine(s string) string {
	lines := strings.Split(s, "\n")
	for _, marker := range []string{"Cannot find module", "no such command", "not found", "Could not resolve", "required capability"} {
		for _, line := range lines {
			if strings.Contains(line, marker) {
				return strings.TrimSpace(line)
			}
		}
	}
	return informativeLine(s)
}

func containsString(values []string, want string) bool {
	return slices.Contains(values, want)
}
