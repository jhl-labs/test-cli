package ingest

import (
	"bytes"
	"regexp"
	"strconv"
	"unicode"
)

var xmlNumericCharRef = regexp.MustCompile(`&#(x[0-9a-fA-F]+|[0-9]+);`)

// sanitizeXMLText replaces characters that XML 1.0 forbids (raw control bytes
// and numeric references to them, typically ANSI color codes captured from
// test output) with U+FFFD. encoding/xml otherwise rejects the whole document.
func sanitizeXMLText(data []byte) []byte {
	clean := data
	if bytes.ContainsFunc(data, illegalXMLRune) {
		clean = bytes.Map(func(r rune) rune {
			if illegalXMLRune(r) {
				return '\uFFFD'
			}
			return r
		}, data)
	}
	if !bytes.Contains(clean, []byte("&#")) {
		return clean
	}
	return xmlNumericCharRef.ReplaceAllFunc(clean, func(ref []byte) []byte {
		digits, base := string(ref[len("&#"):len(ref)-len(";")]), 10
		if digits[0] == 'x' {
			digits, base = digits[1:], 16
		}
		code, err := strconv.ParseUint(digits, base, runeBits)
		if err != nil || illegalXMLRune(rune(code)) {
			return []byte("\uFFFD")
		}
		return ref
	})
}

// Code points excluded by the XML 1.0 Char production
// (https://www.w3.org/TR/xml/#charsets).
const (
	xmlFirstPrintable   = 0x20 // below this only tab, LF and CR are legal
	xmlSurrogateFirst   = 0xD800
	xmlSurrogateLast    = 0xDFFF
	xmlNoncharacterFFFE = 0xFFFE
	xmlNoncharacterFFFF = 0xFFFF
	runeBits            = 32
)

func illegalXMLRune(r rune) bool {
	switch {
	case r == '\t', r == '\n', r == '\r':
		return false
	case r < xmlFirstPrintable, r == xmlNoncharacterFFFE, r == xmlNoncharacterFFFF, r > unicode.MaxRune:
		return true
	case r >= xmlSurrogateFirst && r <= xmlSurrogateLast:
		return true
	}
	return false
}
