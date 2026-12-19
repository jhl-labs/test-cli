package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhl-labs/test-cli/internal/model"
)

func TestLoadNativeArtifactsDispatchesEveryFormat(t *testing.T) {
	dir := t.TempDir()
	testCases := []struct {
		name, format, data string
	}{
		{"junit.xml", FormatJUnit, `<testsuite name="suite"><testcase name="passes"/></testsuite>`},
		{"gotest.json", FormatGoJSON, "{\"Action\":\"run\",\"Package\":\"example/p\",\"Test\":\"TestPass\"}\n{\"Action\":\"pass\",\"Package\":\"example/p\",\"Test\":\"TestPass\",\"Elapsed\":0.01}\n"},
	}
	for _, tc := range testCases {
		path := filepath.Join(dir, tc.name)
		if err := os.WriteFile(path, []byte(tc.data), 0o644); err != nil {
			t.Fatal(err)
		}
		suites, format, err := LoadTests(path, "python")
		if err != nil || format != tc.format || len(suites) == 0 {
			t.Errorf("LoadTests(%s) = format %q, suites %d, err %v", tc.name, format, len(suites), err)
		}
	}

	coverageCases := []struct {
		name, format, data string
	}{
		{"coverage.out", FormatGoCover, "mode: set\nexample/a.go:1.1,2.1 1 1\n"},
		{"cobertura.xml", FormatCobertura, `<coverage><packages><package><classes><class filename="a.py"><lines><line number="1" hits="1"/></lines></class></classes></package></packages></coverage>`},
		{"lcov.info", FormatLCOV, "SF:a.js\nDA:1,1\nend_of_record\n"},
		{"jacoco.xml", FormatJaCoCo, `<!DOCTYPE report PUBLIC "-//JACOCO//DTD Report 1.1//EN" "report.dtd"><report name="app"><package name="p"><sourcefile name="A.java"><line nr="1" mi="0" ci="1"/></sourcefile></package></report>`},
	}
	for _, tc := range coverageCases {
		path := filepath.Join(dir, tc.name)
		if err := os.WriteFile(path, []byte(tc.data), 0o644); err != nil {
			t.Fatal(err)
		}
		files, format, err := LoadCoverage(path, "python")
		if err != nil || format != tc.format || len(files) == 0 {
			t.Errorf("LoadCoverage(%s) = format %q, files %d, err %v", tc.name, format, len(files), err)
		}
	}

	unknown := filepath.Join(dir, "unknown.txt")
	if err := os.WriteFile(unknown, []byte("not a supported artifact"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadTests(unknown, ""); err == nil {
		t.Error("unknown test artifact should fail")
	}
	if _, _, err := LoadCoverage(unknown, ""); err == nil {
		t.Error("unknown coverage artifact should fail")
	}
	if _, _, err := LoadTests(filepath.Join(dir, "missing"), ""); err == nil {
		t.Error("missing test artifact should fail")
	}
	if _, _, err := LoadCoverage(filepath.Join(dir, "missing"), ""); err == nil {
		t.Error("missing coverage artifact should fail")
	}
}

func TestDetectAndParseJUnit(t *testing.T) {
	data := []byte(`<?xml version="1.0"?>
<testsuites>
  <testsuite name="math" time="0.5">
    <testcase name="adds" classname="MathTest" time="0.1"/>
    <testcase name="divides" classname="MathTest" time="0.2">
      <failure message="want 2 got 3">assert 3 == 2</failure>
    </testcase>
    <testcase name="todo" classname="MathTest"><skipped message="later"/></testcase>
  </testsuite>
</testsuites>`)

	if got := DetectTestFormat(data); got != FormatJUnit {
		t.Fatalf("DetectTestFormat = %q, want junit", got)
	}
	suites, err := ParseJUnit(data, "python")
	if err != nil {
		t.Fatalf("ParseJUnit: %v", err)
	}
	if len(suites) != 1 {
		t.Fatalf("got %d suites, want 1", len(suites))
	}
	s := suites[0]
	if s.Language != "python" {
		t.Errorf("language = %q", s.Language)
	}
	if len(s.Cases) != 3 {
		t.Fatalf("got %d cases, want 3", len(s.Cases))
	}
	statuses := map[string]string{}
	for _, c := range s.Cases {
		statuses[c.Name] = c.Status
	}
	if statuses["adds"] != model.StatusPassed {
		t.Errorf("adds = %q", statuses["adds"])
	}
	if statuses["divides"] != model.StatusFailed {
		t.Errorf("divides = %q", statuses["divides"])
	}
	if statuses["todo"] != model.StatusSkipped {
		t.Errorf("todo = %q", statuses["todo"])
	}
}

func TestParseJUnitBareSuite(t *testing.T) {
	data := []byte(`<testsuite name="solo"><testcase name="ok" time="0.01"/></testsuite>`)
	suites, err := ParseJUnit(data, "java")
	if err != nil {
		t.Fatalf("ParseJUnit: %v", err)
	}
	if len(suites) != 1 || len(suites[0].Cases) != 1 {
		t.Fatalf("unexpected suites: %+v", suites)
	}
}

func TestParseJUnitCasesDirectlyUnderSuites(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="utf-8"?>
<testsuites>
  <testcase name="extractClientInfo should extract x-real-ip" time="0.000914" classname="test"/>
  <testcase name="failing case" time="0.000202" classname="test">
    <failure message="want true got false">assertion failed</failure>
  </testcase>
</testsuites>`)

	suites, err := ParseJUnit(data, "typescript")
	if err != nil {
		t.Fatalf("ParseJUnit: %v", err)
	}
	if len(suites) != 1 {
		t.Fatalf("got %d suites, want 1", len(suites))
	}
	if suites[0].Name != "tests" {
		t.Errorf("suite name = %q, want tests", suites[0].Name)
	}
	if len(suites[0].Cases) != 2 {
		t.Fatalf("got %d cases, want 2", len(suites[0].Cases))
	}
	if suites[0].Cases[0].Status != model.StatusPassed {
		t.Errorf("first status = %q, want passed", suites[0].Cases[0].Status)
	}
	if suites[0].Cases[1].Status != model.StatusFailed {
		t.Errorf("second status = %q, want failed", suites[0].Cases[1].Status)
	}
}

func TestParseJUnitEmptySuitesWrapper(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<testsuites name="jest tests" tests="0" failures="0" errors="0" time="0.251">
</testsuites>`)

	if got := DetectTestFormat(data); got != FormatJUnit {
		t.Fatalf("DetectTestFormat = %q, want junit", got)
	}
	suites, err := ParseJUnit(data, "typescript")
	if err != nil {
		t.Fatalf("ParseJUnit: %v", err)
	}
	if len(suites) != 0 {
		t.Fatalf("got %d suites, want 0", len(suites))
	}
}

func TestParseGoJSON(t *testing.T) {
	data := []byte(`{"Action":"run","Package":"p","Test":"TestA"}
{"Action":"output","Package":"p","Test":"TestA","Output":"ok\n"}
{"Action":"pass","Package":"p","Test":"TestA","Elapsed":0.01}
{"Action":"run","Package":"p","Test":"TestB"}
{"Action":"output","Package":"p","Test":"TestB","Output":"boom\n"}
{"Action":"fail","Package":"p","Test":"TestB","Elapsed":0.02}`)

	if got := DetectTestFormat(data); got != FormatGoJSON {
		t.Fatalf("DetectTestFormat = %q, want go-json", got)
	}
	suites, err := ParseGoJSON(data)
	if err != nil {
		t.Fatalf("ParseGoJSON: %v", err)
	}
	if len(suites) != 1 {
		t.Fatalf("got %d suites", len(suites))
	}
	if len(suites[0].Cases) != 2 {
		t.Fatalf("got %d cases", len(suites[0].Cases))
	}
	var fail *model.TestCase
	for i := range suites[0].Cases {
		if suites[0].Cases[i].Name == "TestB" {
			fail = &suites[0].Cases[i]
		}
	}
	if fail == nil || fail.Status != model.StatusFailed {
		t.Fatalf("TestB not failed: %+v", fail)
	}
	if fail.Message != "boom" {
		t.Errorf("TestB message = %q, want boom", fail.Message)
	}
}

func TestParseGoJSONRecoversSubSecondDurationFromEventTimes(t *testing.T) {
	data := []byte(`{"Time":"2026-01-01T00:00:00Z","Action":"run","Package":"p","Test":"TestFast"}
{"Time":"2026-01-01T00:00:00.015Z","Action":"pass","Package":"p","Test":"TestFast","Elapsed":0}`)
	suites, err := ParseGoJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(suites) != 1 || len(suites[0].Cases) != 1 {
		t.Fatalf("unexpected suites: %+v", suites)
	}
	if got := suites[0].Cases[0].DurationMs; got != 15 {
		t.Errorf("duration = %v ms, want 15", got)
	}
}

func TestParseGoJSONDoesNotTreatIncompleteOrPackageFailureAsPassing(t *testing.T) {
	data := []byte(`{"Action":"run","Package":"p","Test":"TestIncomplete"}
{"Action":"output","Package":"broken","Output":"build failed\n"}
{"Action":"fail","Package":"broken","Elapsed":0.01}`)
	suites, err := ParseGoJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(suites) != 2 {
		t.Fatalf("suites = %+v", suites)
	}
	for _, suite := range suites {
		if len(suite.Cases) != 1 || suite.Cases[0].Status != model.StatusError {
			t.Fatalf("non-terminal Go failure was treated as passing: %+v", suite)
		}
	}
}

func TestParseGoJSONRejectsCorruptEventStream(t *testing.T) {
	_, err := ParseGoJSON([]byte("{\"Action\":\"run\",\"Package\":\"p\",\"Test\":\"T\"}\n{bad json}"))
	if err == nil {
		t.Fatal("corrupt go test JSON should fail ingestion")
	}
}

func TestParseCobertura(t *testing.T) {
	data := []byte(`<?xml version="1.0"?>
<coverage>
  <packages>
    <package name="p">
      <classes>
        <class filename="src/a.py">
          <lines>
            <line number="1" hits="3"/>
            <line number="2" hits="0"/>
            <line number="3" hits="1" branch="true" condition-coverage="50% (1/2)"/>
          </lines>
        </class>
      </classes>
    </package>
  </packages>
</coverage>`)

	if got := DetectCoverageFormat(data); got != FormatCobertura {
		t.Fatalf("DetectCoverageFormat = %q, want cobertura", got)
	}
	files, err := ParseCobertura(data, "python")
	if err != nil {
		t.Fatalf("ParseCobertura: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files", len(files))
	}
	f := files[0]
	if f.Path != "src/a.py" {
		t.Errorf("path = %q", f.Path)
	}
	if f.Lines.Total != 3 || f.Lines.Covered != 2 {
		t.Errorf("lines = %d/%d, want 2/3", f.Lines.Covered, f.Lines.Total)
	}
	if f.Branches.Total != 2 || f.Branches.Covered != 1 {
		t.Errorf("branches = %d/%d, want 1/2", f.Branches.Covered, f.Branches.Total)
	}
}

func TestParseCoberturaSkipsGitOpsQualitySmokeCoverage(t *testing.T) {
	data := []byte(`<?xml version="1.0"?>
<coverage version="gitops-quality-smoke">
  <packages>
    <package name="static">
      <classes>
        <class filename="src/a.ts">
          <lines>
            <line number="1" hits="1"/>
            <line number="2" hits="1"/>
          </lines>
        </class>
      </classes>
    </package>
  </packages>
</coverage>`)

	files, err := ParseCobertura(data, "typescript")
	if err != nil {
		t.Fatalf("ParseCobertura: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("got %d files, want synthetic smoke coverage skipped", len(files))
	}
}

func TestParseLCOV(t *testing.T) {
	data := []byte(`TN:
SF:src/index.ts
DA:1,5
DA:2,0
BRDA:2,0,0,1
BRDA:2,0,1,-
end_of_record
`)
	if got := DetectCoverageFormat(data); got != FormatLCOV {
		t.Fatalf("DetectCoverageFormat = %q, want lcov", got)
	}
	files, err := ParseLCOV(data, "typescript")
	if err != nil {
		t.Fatalf("ParseLCOV: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files", len(files))
	}
	f := files[0]
	if f.Lines.Covered != 1 || f.Lines.Total != 2 {
		t.Errorf("lines = %d/%d", f.Lines.Covered, f.Lines.Total)
	}
	if f.Branches.Total != 2 || f.Branches.Covered != 1 {
		t.Errorf("branches = %d/%d", f.Branches.Covered, f.Branches.Total)
	}
}

func TestParseGoCover(t *testing.T) {
	data := []byte(`mode: set
github.com/x/y/a.go:10.20,12.2 2 1
github.com/x/y/a.go:14.2,15.10 1 0
`)
	if got := DetectCoverageFormat(data); got != FormatGoCover {
		t.Fatalf("DetectCoverageFormat = %q, want go-cover", got)
	}
	files, err := ParseGoCover(data, "go")
	if err != nil {
		t.Fatalf("ParseGoCover: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files", len(files))
	}
	// Lines 10,11,12 covered (count 1); 14,15 not (count 0) => 3 covered of 5.
	f := files[0]
	if f.Lines.Total != 5 || f.Lines.Covered != 3 {
		t.Errorf("lines = %d/%d, want 3/5", f.Lines.Covered, f.Lines.Total)
	}
}

func TestParseGoCoverBoundsCorruptBlockExpansion(t *testing.T) {
	data := []byte("mode: set\napp.go:1.1,999999999.1 1 1\napp.go:7.1,7.2 1 1\n")
	files, err := ParseGoCover(data, "go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Lines.Total != 1 || files[0].LineHits[0].Line != 7 {
		t.Fatalf("corrupt coverage range was expanded: %+v", files)
	}
}

func TestParseJaCoCo(t *testing.T) {
	data := []byte(`<?xml version="1.0"?>
<!DOCTYPE report PUBLIC "-//JACOCO//DTD Report 1.1//EN" "report.dtd">
<report name="app">
  <package name="com/x">
    <sourcefile name="App.java">
      <line nr="3" mi="0" ci="4" mb="0" cb="2"/>
      <line nr="4" mi="2" ci="0" mb="2" cb="0"/>
    </sourcefile>
  </package>
</report>`)
	if got := DetectCoverageFormat(data); got != FormatJaCoCo {
		t.Fatalf("DetectCoverageFormat = %q, want jacoco", got)
	}
	files, err := ParseJaCoCo(data, "java")
	if err != nil {
		t.Fatalf("ParseJaCoCo: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files", len(files))
	}
	f := files[0]
	if f.Path != "com/x/App.java" {
		t.Errorf("path = %q", f.Path)
	}
	if f.Lines.Covered != 1 || f.Lines.Total != 2 {
		t.Errorf("lines = %d/%d", f.Lines.Covered, f.Lines.Total)
	}
	if f.Branches.Covered != 2 || f.Branches.Total != 4 {
		t.Errorf("branches = %d/%d", f.Branches.Covered, f.Branches.Total)
	}
}

func TestCoverageParsersIgnoreMalformedLineEvidence(t *testing.T) {
	lcov := []byte("SF:src/app.ts\nDA:not-a-line,1\nDA:0,1\nDA:2,nope\nDA:3,1\nBRDA:3,0,0,nope\nBRDA:3,0,1,-\nend_of_record\n")
	files, err := ParseLCOV(lcov, "typescript")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Lines.Total != 1 || files[0].Lines.Covered != 1 || files[0].Branches.Total != 1 {
		t.Fatalf("malformed LCOV entries affected metrics: %+v", files)
	}

	cobertura := []byte(`<coverage><packages><package><classes><class filename=""><lines><line number="1" hits="1"/></lines></class><class filename="app.py"><lines><line number="0" hits="1"/><line number="2" hits="-1"/><line number="3" hits="1" condition-coverage="bad (x/2)"/></lines></class></classes></package></packages></coverage>`)
	files, err = ParseCobertura(cobertura, "python")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Lines.Total != 2 || files[0].Lines.Covered != 1 || files[0].Branches.Total != 0 {
		t.Fatalf("malformed Cobertura entries affected metrics: %+v", files)
	}
}

func TestParseGoJSONSurfacesBuildFailureDiagnostics(t *testing.T) {
	// Go 1.24+ reports compiler output against an ImportPath and links it to the
	// package through FailedBuild on the terminal event.
	data := []byte(`{"ImportPath":"example.com/x/bad [example.com/x/bad.test]","Action":"build-output","Output":"# example.com/x/bad [example.com/x/bad.test]\n"}
{"ImportPath":"example.com/x/bad [example.com/x/bad.test]","Action":"build-output","Output":"bad/bad.go:2:23: undefined: undefinedThing\n"}
{"ImportPath":"example.com/x/bad [example.com/x/bad.test]","Action":"build-fail"}
{"Action":"start","Package":"example.com/x/bad"}
{"Action":"output","Package":"example.com/x/bad","Output":"FAIL\texample.com/x/bad [build failed]\n"}
{"Action":"fail","Package":"example.com/x/bad","Elapsed":0,"FailedBuild":"example.com/x/bad [example.com/x/bad.test]"}`)
	if DetectTestFormat(data) != FormatGoJSON {
		t.Fatalf("format = %s, want go-json", DetectTestFormat(data))
	}
	suites, err := ParseGoJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(suites) != 1 || len(suites[0].Cases) != 1 {
		t.Fatalf("suites = %+v", suites)
	}
	c := suites[0].Cases[0]
	if c.Status != model.StatusError || c.Message != "build failed: bad/bad.go:2:23: undefined: undefinedThing" {
		t.Errorf("case = %+v", c)
	}
	if !strings.Contains(c.Detail, "undefined: undefinedThing") {
		t.Errorf("detail lost compiler output: %q", c.Detail)
	}
}

func TestDetectGoJSONToleratesLeadingNoise(t *testing.T) {
	data := []byte("go: downloading example.com/dep v1.0.0\n\n{\"Action\":\"start\",\"Package\":\"p\"}\n")
	if got := DetectTestFormat(data); got != FormatGoJSON {
		t.Errorf("format = %s, want go-json", got)
	}
	if got := DetectTestFormat([]byte(`{"name":"not go test"}`)); got == FormatGoJSON {
		t.Error("plain JSON must not be detected as go test output")
	}
}

func TestParseJUnitToleratesReporterQuirks(t *testing.T) {
	// Locale-formatted/empty durations and ANSI escapes (raw or as numeric
	// references) are cosmetic; none may discard the file's results.
	data := []byte("<testsuite name=\"s\" time=\"1,234.5\">" +
		"<testcase name=\"a\" classname=\"c\" time=\"0,5\"><failure message=\"m\">x &#27;[31mred &#x1B;[0m \x1b[1mbold &#233;</failure></testcase>" +
		"<testcase name=\"b\" classname=\"c\" time=\"\"/>" +
		"<testcase name=\"c\" classname=\"c\" time=\"n/a\"/>" +
		"</testsuite>")
	suites, err := ParseJUnit(data, "java")
	if err != nil {
		t.Fatal(err)
	}
	if len(suites) != 1 || len(suites[0].Cases) != 3 {
		t.Fatalf("suites = %+v", suites)
	}
	s := suites[0]
	if s.DurationMs != 1234500 || s.Cases[0].DurationMs != 500 || s.Cases[1].DurationMs != 0 || s.Cases[2].DurationMs != 0 {
		t.Errorf("durations = %v / %v %v %v", s.DurationMs, s.Cases[0].DurationMs, s.Cases[1].DurationMs, s.Cases[2].DurationMs)
	}
	detail := s.Cases[0].Detail
	if s.Cases[0].Status != model.StatusFailed || strings.ContainsRune(detail, 0x1b) || !strings.Contains(detail, "red") || !strings.Contains(detail, "é") {
		t.Errorf("failure = %+v", s.Cases[0])
	}
}

func TestCoberturaMergesEquivalentFilenamesAndExposesSources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coverage.xml")
	doc := `<coverage version="7"><sources><source> /repo/src/pkg </source><source></source></sources><packages><package><classes>
<class filename="./mod.py"><lines><line number="1" hits="1"/></lines></class>
<class filename="mod.py"><lines><line number="2" hits="0"/></lines></class>
</classes></package></packages></coverage>`
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	artifact, err := LoadCoverageArtifact(path, "python")
	if err != nil {
		t.Fatal(err)
	}
	if artifact.Format != FormatCobertura || len(artifact.Files) != 1 || artifact.Files[0].Path != "mod.py" || artifact.Files[0].Lines.Total != 2 {
		t.Errorf("artifact = %+v", artifact)
	}
	if len(artifact.SourceRoots) != 1 || artifact.SourceRoots[0] != "/repo/src/pkg" {
		t.Errorf("source roots = %q", artifact.SourceRoots)
	}
}
