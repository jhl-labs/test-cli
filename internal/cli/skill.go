package cli

import (
	"embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/jhl-labs/test-cli/internal/model"
	"github.com/jhl-labs/test-cli/internal/version"
)

//go:embed templates/skill.md.tmpl
var skillFS embed.FS

var skillTmpl = template.Must(template.ParseFS(skillFS, "templates/skill.md.tmpl"))

const (
	maxSkillNameLength = 64
	skillFileName      = "SKILL.md"
	skillFilePerm      = 0o644
)

// skillData is the view model of templates/skill.md.tmpl.
type skillData struct {
	Name        string
	Title       string
	Schema      string
	ToolVersion string
}

// runGenerateSkill writes an AI-agent skill (SKILL.md) describing how to drive
// test-cli. The default layout (.claude/skills/<name>/SKILL.md) is directly
// consumable by Claude Code and compatible agents.
func runGenerateSkill(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("generate-skill", stderr)
	out := fs.String("out", ".claude/skills", "directory to write the skill into")
	name := fs.String("name", "test-runner", "skill name (kebab-case)")
	title := fs.String("title", "Run tests & coverage with test-cli", "human-readable skill title")
	stdoutOnly := fs.Bool("stdout", false, "print the skill to stdout instead of writing files")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	data := skillData{Name: *name, Title: *title, Schema: model.SchemaID, ToolVersion: version.Long()}
	if err := validateSkillRequest(fs.Args(), data); err != nil {
		fmt.Fprintf(stderr, "test-cli generate-skill: %v\n", err)
		return ExitUsage
	}

	var buf strings.Builder
	if err := skillTmpl.Execute(&buf, data); err != nil {
		return runFailure(stderr, err)
	}
	if *stdoutOnly {
		fmt.Fprint(stdout, buf.String())
		return ExitOK
	}
	path, err := writeSkill(filepath.Join(*out, *name), buf.String())
	if err != nil {
		return runFailure(stderr, err)
	}
	fmt.Fprintf(stdout, "wrote %s\n", path)
	return ExitOK
}

func validateSkillRequest(positional []string, data skillData) error {
	if len(positional) > 0 {
		return fmt.Errorf("unexpected positional argument %q", positional[0])
	}
	if !validSkillName(data.Name) {
		return fmt.Errorf("--name must be 1-64 lowercase letters, digits, or single hyphens")
	}
	if strings.TrimSpace(data.Title) == "" || strings.ContainsAny(data.Title, "\r\n") {
		return fmt.Errorf("--title must be a non-empty single line")
	}
	return nil
}

// writeSkill stores the rendered skill in dir and returns the file path.
func writeSkill(dir, content string) (string, error) {
	if err := os.MkdirAll(dir, outputDirPerm); err != nil {
		return "", err
	}
	path := filepath.Join(dir, skillFileName)
	if err := os.WriteFile(path, []byte(content), skillFilePerm); err != nil {
		return "", err
	}
	return path, nil
}

// validSkillName accepts 1-64 lowercase letters, digits, or hyphens, where
// hyphens only separate non-empty segments (no leading, trailing, or doubled
// hyphen).
func validSkillName(name string) bool {
	if len(name) == 0 || len(name) > maxSkillNameLength {
		return false
	}
	if strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") || strings.Contains(name, "--") {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool { return !isSkillNameRune(r) })
}

func isSkillNameRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-'
}
