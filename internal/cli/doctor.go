package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/jhl-labs/test-cli/internal/config"
	"github.com/jhl-labs/test-cli/internal/lang"
)

// runDoctor verifies every capability used by each detected language's default
// command (or the executable of a configured override). It exits
// ExitEnvironment when CI cannot produce the promised test/coverage artifacts.
func runDoctor(args []string, stdout, stderr io.Writer) int {
	command := projectCommand{
		name:        "doctor",
		switchName:  "all",
		switchUsage: "check every supported language, not just detected ones",
		inspect:     doctor,
	}
	return command.run(args, stdout, stderr)
}

// doctor prints toolchain readiness; the --all switch widens the check from
// detected languages to every supported one.
func doctor(p projectInvocation) int {
	fmt.Fprintf(p.stdout, "test-cli doctor — %s\n\n", p.root)
	checked, missing := checkToolchains(p.stdout, p.root, p.cfg, p.enabled)
	if checked == 0 {
		fmt.Fprintln(p.stdout, "  no supported languages detected (use --all to list every toolchain)")
	}
	if missing > 0 {
		fmt.Fprintf(p.stderr, "\n%d detected language(s) are missing a toolchain.\n", missing)
		return ExitEnvironment
	}
	fmt.Fprintln(p.stdout, "\nAll detected toolchains are available.")
	return ExitOK
}

// checkToolchains prints one readiness row per language in scope and returns
// how many languages were checked and how many detected ones lack a toolchain.
func checkToolchains(stdout io.Writer, root string, cfg config.Config, all bool) (checked, missing int) {
	for _, a := range lang.Registry {
		detected := languageInUse(a, root, cfg)
		if !detected && !all {
			continue
		}
		checked++
		state := inspectToolchain(root, a, cfg.Commands[a.Name])
		switch {
		case !detected:
			fmt.Fprintf(stdout, "  - %-22s not in project; %s\n", a.Title, readinessText(state))
		case state.Ready:
			fmt.Fprintf(stdout, "  ✓ %-22s %s\n", a.Title, readinessText(state))
		default:
			missing++
			fmt.Fprintf(stdout, "  ✗ %-22s missing: %s\n", a.Title, strings.Join(state.Missing, "; "))
		}
	}
	return checked, missing
}
