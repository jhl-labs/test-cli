package ingest

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/*.golden.json from current parser output")

// assertGolden pins a parser's complete normalized output (values and order)
// so refactors of the parsers cannot change observable behaviour unnoticed.
func assertGolden(t *testing.T, name string, got any) {
	t.Helper()
	data, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	path := filepath.Join("testdata", name+".golden.json")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden (run with -update): %v", err)
	}
	if string(want) != string(data) {
		t.Fatalf("%s output changed.\n--- want\n%s\n--- got\n%s", name, want, data)
	}
}

func TestCharacterizeParseGoCover(t *testing.T) {
	profile := strings.Join([]string{
		"mode: count",
		"",
		"no-colon-line",
		":1.1,2.2 1 1",
		"example.com/m/a.go:1.1,2.2 1",
		"example.com/m/a.go:1.1 1 1",
		"example.com/m/a.go:1.1,2.2 0 1",
		"example.com/m/a.go:1.1,2.2 x 1",
		"example.com/m/a.go:1.1,2.2 1 -3",
		"example.com/m/a.go:0.1,2.2 1 1",
		"example.com/m/a.go:5.1,4.2 1 1",
		"example.com/m/a.go:x.1,4.2 1 1",
		"example.com/m/b.go:10.1,12.5 2 0",
		"./example.com/m/a.go:3.1,5.9 2 4",
		"example.com/m/b.go:11.1,11.9 1 7",
		"example.com/m/b.go:11.1,12.9 1 2",
		"./example.com/m/a.go:5.1,6.9 1 0",
		"  example.com/m/c.go:1.1,1.5 1 1  ",
	}, "\n")
	files, err := ParseGoCover([]byte(profile), "go")
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "gocover", files)

	if files, err := ParseGoCover([]byte("mode: set\n"), "go"); err != nil || files != nil {
		t.Fatalf("empty profile = %#v, %v; want nil, nil", files, err)
	}
	if _, err := ParseGoCover([]byte("a.go:1.1,2.2 1 "+strings.Repeat("9", 5*1024*1024)), "go"); err == nil {
		t.Fatal("over-long line must surface the scanner error")
	}
}

func TestCharacterizeParseLCOV(t *testing.T) {
	tracefile := strings.Join([]string{
		"TN:suite",
		"DA:1,1",
		"SF:./src/a.ts",
		"DA:1,3",
		"DA:2,0",
		"DA:3",
		"DA:0,1",
		"DA:x,1",
		"DA:4,-1",
		"DA:5,2,checksum",
		"BRDA:1,0,0,2",
		"BRDA:1,0,1,-",
		"BRDA:1,0,2,0",
		"BRDA:1,0,3,x",
		"BRDA:1,0",
		"LF:4",
		"SF:src\\b.ts",
		"DA:7,1",
		"end_of_record",
		"end_of_record",
		"DA:9,9",
		"SF:",
		"DA:1,1",
		"end_of_record",
		"SF:   ",
		"SF:src/c.ts",
		"  DA:2,5  ",
	}, "\n")
	files, err := ParseLCOV([]byte(tracefile), "typescript")
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "lcov", files)

	if files, err := ParseLCOV(nil, "x"); err != nil || files != nil {
		t.Fatalf("empty tracefile = %#v, %v; want nil, nil", files, err)
	}
	if _, err := ParseLCOV([]byte("SF:a\nDA:1,"+strings.Repeat("9", 5*1024*1024)), "x"); err == nil {
		t.Fatal("over-long line must surface the scanner error")
	}
}

func TestCharacterizeParseGoJSON(t *testing.T) {
	stream := strings.Join([]string{
		`go: downloading toolchain`,
		``,
		`{"Action":"build-output","ImportPath":"example.com/broken [example.com/broken.test]","Output":"# example.com/broken [example.com/broken.test]\n"}`,
		`{"Action":"build-output","ImportPath":"example.com/broken [example.com/broken.test]","Output":"./x_test.go:3:1: undefined: nope\n"}`,
		`{"Action":"build-fail","ImportPath":"example.com/broken [example.com/broken.test]"}`,
		`{"Action":"build-output","ImportPath":"example.com/banner [example.com/banner.test]","Output":"# example.com/banner\n"}`,
		`{"Action":"start","Package":"example.com/z"}`,
		`{"Time":"2026-01-02T03:04:05Z","Action":"run","Package":"example.com/z","Test":"TestPass"}`,
		`{"Action":"output","Package":"example.com/z","Test":"TestPass","Output":"=== RUN   TestPass\n"}`,
		`{"Time":"2026-01-02T03:04:05.25Z","Action":"pass","Package":"example.com/z","Test":"TestPass"}`,
		`{"Action":"run","Package":"example.com/z","Test":"TestFail"}`,
		`{"Action":"output","Package":"example.com/z","Test":"TestFail","Output":"    x_test.go:9: boom\n"}`,
		`{"Action":"output","Package":"example.com/z","Test":"TestFail","Output":"    more context\n"}`,
		`{"Action":"fail","Package":"example.com/z","Test":"TestFail","Elapsed":0.5}`,
		`{"Action":"run","Package":"example.com/z","Test":"TestSkip"}`,
		`{"Action":"output","Package":"example.com/z","Test":"TestSkip","Output":"    x_test.go:12: not on this OS\n"}`,
		`{"Time":"2026-01-02T03:04:05Z","Action":"skip","Package":"example.com/z","Test":"TestSkip"}`,
		`{"Action":"run","Package":"example.com/z","Test":"TestHang"}`,
		`{"Action":"pause","Package":"example.com/z","Test":"TestHang"}`,
		`{"Action":"output","Package":"example.com/z","Output":"FAIL\n"}`,
		`{"Action":"fail","Package":"example.com/z","Elapsed":1}`,
		`{"Action":"output","Package":"example.com/a","Test":"TestSilentFail","Output":"single line"}`,
		`{"Action":"fail","Package":"example.com/a","Test":"TestSilentFail"}`,
		`{"Action":"pass","Package":"example.com/a","Test":"TestSilentFail","Elapsed":0.002}`,
		`{"Action":"pass","Package":"example.com/a"}`,
		`{"Action":"output","Package":"example.com/crash","Output":"FAIL\n"}`,
		`{"Action":"output","Package":"example.com/crash","Output":"exit status 2\n"}`,
		`{"Action":"fail","Package":"example.com/crash"}`,
		`{"Action":"output","Package":"example.com/panic","Output":"panic: init exploded\n"}`,
		`{"Action":"output","Package":"example.com/panic","Output":"goroutine 1 [running]:\n"}`,
		`{"Action":"fail","Package":"example.com/panic"}`,
		`{"Action":"output","Package":"example.com/broken","Output":"FAIL\texample.com/broken [build failed]\n"}`,
		`{"Action":"fail","Package":"example.com/broken","FailedBuild":"example.com/broken [example.com/broken.test]"}`,
		`{"Action":"fail","Package":"example.com/banner","FailedBuild":"example.com/banner [example.com/banner.test]"}`,
		`{"Action":"fail","Package":"example.com/nobuild","FailedBuild":"example.com/unknown"}`,
		`{"Action":"skip","Package":"example.com/empty"}`,
		`{"Action":"output","Output":"orphan event without package"}`,
		`{"Action":"fail","Test":"TestNoPackage"}`,
	}, "\n")
	suites, err := ParseGoJSON([]byte(stream))
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "gojson", suites)

	if suites, err := ParseGoJSON([]byte("not json\n")); err != nil || suites != nil {
		t.Fatalf("no events = %#v, %v; want nil, nil", suites, err)
	}
	_, err = ParseGoJSON([]byte("{bad\n{\"Action\":\"pass\",\"Package\":\"p\"}\n{also bad\n"))
	if err == nil || err.Error() != "go test JSON contains 2 malformed event(s)" {
		t.Fatalf("malformed error = %v", err)
	}
	if _, err := ParseGoJSON([]byte(`{"Action":"output","Output":"` + strings.Repeat("x", 5*1024*1024) + `"}`)); err == nil {
		t.Fatal("over-long line must surface the scanner error")
	}
}

func TestCharacterizeGoJSONTextHelpers(t *testing.T) {
	for in, want := range map[string]string{"": "", "  one  ": "one", " first \nsecond": "first", "\nsecond": ""} {
		if got := firstLine(in); got != want {
			t.Errorf("firstLine(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"": "", "# pkg\n\n  ./a.go:1: bad \nnext": "./a.go:1: bad", "# only\n# banners": ""} {
		if got := firstDiagnosticLine(in); got != want {
			t.Errorf("firstDiagnosticLine(%q) = %q, want %q", in, got, want)
		}
	}
	if looksLikeGoJSON([]byte(strings.Repeat("noise\n", 25) + `{"Action":"run"}`)) {
		t.Error("an event after more than 20 noise lines must not be sniffed as go-json")
	}
	if looksLikeGoJSON([]byte(`{"NotAnEvent":true}`)) {
		t.Error("JSON without an Action must not be sniffed as go-json")
	}
}

func TestCharacterizeParseCobertura(t *testing.T) {
	doc := `<?xml version="1.0"?>
<coverage version="7.4">
  <sources><source> /repo/src </source><source>  </source><source>/repo/lib</source></sources>
  <packages>
    <package><classes>
      <class filename="./pkg/a.py"><lines>
        <line number="1" hits="2"/>
        <line number="2" hits="-4"/>
        <line number="0" hits="9"/>
        <line number="-3" hits="9"/>
        <line number="3" hits="1" branch="true" condition-coverage="50% (1/2)"/>
        <line number="4" hits="0" branch="true" condition-coverage="broken"/>
        <line number="5" hits="0" branch="true" condition-coverage="(3/2)"/>
        <line number="6" hits="0" branch="true" condition-coverage="(0/0)"/>
        <line number="7" hits="0" branch="true" condition-coverage="(1-2)"/>
        <line number="8" hits="0" branch="true" condition-coverage=")1/2("/>
      </lines></class>
      <class filename="  "><lines><line number="1" hits="1"/></lines></class>
      <class filename="pkg\b.py"><lines/></class>
    </classes></package>
    <package><classes>
      <class filename="pkg/a.py"><lines>
        <line number="9" hits="1" condition-coverage="100% (4/4)"/>
      </lines></class>
    </classes></package>
  </packages>
</coverage>`
	files, sources, err := parseCobertura([]byte(doc), "python")
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "cobertura", map[string]any{"files": files, "sources": sources})

	if _, _, err := parseCobertura([]byte("<coverage><packages>"), "python"); err == nil {
		t.Fatal("truncated XML must be an error")
	}
	files, sources, err = parseCobertura([]byte(`<coverage><packages/></coverage>`), "python")
	if err != nil || files == nil || len(files) != 0 || sources != nil {
		t.Fatalf("empty document = %#v, %#v, %v; want empty non-nil files, nil sources", files, sources, err)
	}
}

func TestCharacterizeParseJaCoCo(t *testing.T) {
	doc := `<report name="jacoco">
  <package name="com/example">
    <sourcefile name="A.java">
      <line nr="1" mi="0" ci="3" mb="1" cb="1"/>
      <line nr="2" mi="2" ci="0" mb="-2" cb="-1"/>
      <line nr="0" mi="0" ci="3" mb="5" cb="5"/>
      <line nr="-1" mi="0" ci="3"/>
      <line nr="3" mi="0" ci="-1" mb="2" cb="0"/>
    </sourcefile>
    <sourcefile name="  "><line nr="1" ci="1"/></sourcefile>
    <sourcefile name="Empty.java"/>
  </package>
  <package>
    <sourcefile name="./Root.java"><line nr="4" ci="1"/></sourcefile>
  </package>
</report>`
	files, err := ParseJaCoCo([]byte(doc), "java")
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "jacoco", files)

	if _, err := ParseJaCoCo([]byte("<report><package>"), "java"); err == nil {
		t.Fatal("truncated XML must be an error")
	}
	if files, err := ParseJaCoCo([]byte("<report/>"), "java"); err != nil || files != nil {
		t.Fatalf("empty report = %#v, %v; want nil, nil", files, err)
	}
}

func TestCharacterizeParseJUnit(t *testing.T) {
	doc := `<testsuites name="root" time="2.5">
  <testcase name="loose" classname="Loose" time="0.25"/>
  <testsuite name="outer" time="1,5" file="outer_test.py">
    <testcase name="ok" classname="C" time="0.001"/>
    <testcase name="err-and-fail" classname="C">
      <failure message="ignored because error wins">f</failure>
      <error message="  kaboom  " type="E">
  trace line 1
  trace line 2
</error>
    </testcase>
    <testcase name="fail-body-only" file="ignored_because_suite_has_file.py">
      <failure>
AssertionError: first line
second line</failure>
      <failure message="second failure is ignored"/>
    </testcase>
    <testcase name="fail-single-line"><failure>  just one line  </failure></testcase>
    <testcase name="fail-empty"><failure/></testcase>
    <testcase name="skip-msg"><skipped message="not today"/></testcase>
    <testcase name="skip-bare"><skipped/></testcase>
    <testsuite name="inner">
      <testcase name="deep" file="inner_test.py" time="oops"/>
      <testcase name="deeper" file="other_test.py"/>
      <testsuite>
        <testcase name="unnamed-suite-case"/>
      </testsuite>
    </testsuite>
    <testsuite name="no-cases-but-children">
      <testsuite name="leaf"><testcase name="leaf-case"/></testsuite>
    </testsuite>
  </testsuite>
  <testsuite name="empty"/>
</testsuites>`
	suites, err := ParseJUnit([]byte(doc), "python")
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "junit", suites)

	unnamedRoot, err := ParseJUnit([]byte(`<testsuites><testcase name="only"/></testsuites>`), "x")
	if err != nil || len(unnamedRoot) != 1 || unnamedRoot[0].Name != "tests" {
		t.Fatalf("unnamed root = %#v, %v", unnamedRoot, err)
	}
	if _, err := ParseJUnit([]byte("<testsuite><testcase>"), "x"); err == nil {
		t.Fatal("truncated XML must be an error")
	}
	if _, err := ParseJUnit([]byte("<other/>"), "x"); err == nil {
		t.Fatal("a non-JUnit root must be an error")
	}
	if suites, err := ParseJUnit([]byte("<testsuite/>"), "x"); err != nil || suites != nil {
		t.Fatalf("empty bare suite = %#v, %v; want nil, nil", suites, err)
	}
	if suites, err := ParseJUnit([]byte(`<testsuite name="named-but-empty"/>`), "x"); err != nil || suites != nil {
		t.Fatalf("named empty bare suite = %#v, %v; want nil, nil", suites, err)
	}
	nested, err := ParseJUnit([]byte(`<testsuite><testsuite name="n"><testcase name="c"/></testsuite></testsuite>`), "x")
	if err != nil || len(nested) != 1 || nested[0].Name != "n" {
		t.Fatalf("bare suite with only nested suites = %#v, %v", nested, err)
	}
}

func TestCharacterizeSharedHelpers(t *testing.T) {
	if got := sniffHead([]byte(strings.Repeat("a", 5000))); len(got) != 4096 {
		t.Errorf("sniffHead kept %d bytes, want 4096", len(got))
	}
	if got := firstNonEmpty("", "  "); got != "" {
		t.Errorf("firstNonEmpty of blanks = %q", got)
	}
	if got := firstNonEmpty(" ", " keep "); got != " keep " {
		t.Errorf("firstNonEmpty = %q, want the untrimmed value", got)
	}
	for in, want := range map[string]string{" ././a\\b.go ": "a/b.go", "": "", "./": "", "/abs/x": "/abs/x"} {
		if got := normalizePath(in); got != want {
			t.Errorf("normalizePath(%q) = %q, want %q", in, got, want)
		}
	}
	for _, r := range []rune{0x00, 0x1F, 0xFFFE, 0xFFFF, 0xD800, 0xDFFF, 0x110000} {
		if !illegalXMLRune(r) {
			t.Errorf("illegalXMLRune(%#x) = false", r)
		}
	}
	for _, r := range []rune{'\t', '\n', '\r', ' ', 'a', 0xD7FF, 0xE000, 0x10FFFF} {
		if illegalXMLRune(r) {
			t.Errorf("illegalXMLRune(%#x) = true", r)
		}
	}
}
