package ingest

import (
	"encoding/xml"
	"path"
	"strings"

	"github.com/jhl-labs/test-cli/internal/model"
)

// JaCoCo is the standard Java/Kotlin coverage format (maven jacoco plugin,
// gradle jacocoTestReport). Its XML model is package > sourcefile > line.
type jacocoReport struct {
	XMLName  xml.Name        `xml:"report"`
	Packages []jacocoPackage `xml:"package"`
}

type jacocoPackage struct {
	Name        string             `xml:"name,attr"`
	SourceFiles []jacocoSourceFile `xml:"sourcefile"`
}

type jacocoSourceFile struct {
	Name  string       `xml:"name,attr"`
	Lines []jacocoLine `xml:"line"`
}

type jacocoLine struct {
	Nr int `xml:"nr,attr"` // line number
	CI int `xml:"ci,attr"` // covered instructions
	MI int `xml:"mi,attr"` // missed instructions
	CB int `xml:"cb,attr"` // covered branches
	MB int `xml:"mb,attr"` // missed branches
}

func looksLikeJaCoCo(data []byte) bool {
	head := strings.ToLower(sniffHead(data))
	return strings.Contains(head, "<report") &&
		(strings.Contains(head, "jacoco") || strings.Contains(head, "<sourcefile"))
}

// ParseJaCoCo parses a JaCoCo XML report into per-file coverage. A line is
// considered covered when it has at least one covered instruction.
func ParseJaCoCo(data []byte, language string) ([]model.FileCoverage, error) {
	var report jacocoReport
	if err := xml.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	var out []model.FileCoverage
	for _, p := range report.Packages {
		for _, sf := range p.SourceFiles {
			if strings.TrimSpace(sf.Name) == "" {
				continue
			}
			fc := model.FileCoverage{Path: jacocoSourcePath(p.Name, sf.Name), Language: language}
			addJaCoCoLines(&fc, sf.Lines)
			out = append(out, fc)
		}
	}
	return out, nil
}

// jacocoSourcePath joins the slash-separated package name and file name.
func jacocoSourcePath(pkg, file string) string {
	if pkg != "" {
		file = path.Join(pkg, file)
	}
	return normalizePath(file)
}

func addJaCoCoLines(fc *model.FileCoverage, lines []jacocoLine) {
	for _, ln := range lines {
		if ln.Nr <= 0 {
			continue
		}
		hits := 0
		if ln.CI > 0 {
			hits = 1
		}
		addLineHit(fc, ln.Nr, hits)
		fc.Branches.Total += max(0, ln.CB) + max(0, ln.MB)
		fc.Branches.Covered += max(0, ln.CB)
	}
}
