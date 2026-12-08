package testlookup

import (
	"strings"

	"adrlint/textx"
)

// Python's text rules live in package textx; these are the one-line forms this package uses.

func pyIsSpace(r rune) bool { return textx.IsSpace(r) }

func pyStrip(s string) string { return textx.Strip(textx.StripIn{Text: s}).Text }

func isWordRune(r rune) bool { return textx.IsWord(r) }

// pySplitLines is str.splitlines(keepends).
func pySplitLines(s string, keepEnds bool) []string {
	return textx.Splitlines(textx.SplitlinesIn{Text: s, KeepEnds: keepEnds}).Lines
}

func casefold(s string) string { return textx.Casefold(textx.CasefoldIn{Text: s}).Text }

// posixParts is PurePosixPath(p).parts: empty and "." segments vanish, a leading "/" is a part.
func posixParts(p string) []string {
	var parts []string
	if strings.HasPrefix(p, "/") {
		parts = append(parts, "/")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg != "" && seg != "." {
			parts = append(parts, seg)
		}
	}
	return parts
}
