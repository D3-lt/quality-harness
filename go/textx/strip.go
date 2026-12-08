package textx

import (
	"strings"
	"unicode/utf8"
)

// Side says which ends Strip trims; the zero value is both (str.strip).
type Side int

const (
	Both  Side = iota // str.strip
	Left              // str.lstrip
	Right             // str.rstrip
)

// EdgeSpace is record._EDGE_SPACE (record.py 804), the cutset of _frontmatter_value.
const EdgeSpace = " \t\n\v\f\r                 　"

// StripIn: Text, which Side, and either Python's whitespace (default) or exactly the
// runes of Cutset (Explicit true).
type StripIn struct {
	Text     string
	Cutset   string
	Explicit bool
	Side     Side
}

// StripOut holds the trimmed text.
type StripOut struct{ Text string }

// Strip is str.strip, lstrip or rstrip, with or without an explicit character set.
func Strip(in StripIn) StripOut {
	match := IsSpace
	if in.Explicit {
		match = func(r rune) bool { return strings.ContainsRune(in.Cutset, r) }
	}
	s := in.Text
	if in.Side != Right {
		for len(s) > 0 {
			r, n := utf8.DecodeRuneInString(s)
			if !match(r) {
				break
			}
			s = s[n:]
		}
	}
	if in.Side != Left {
		for len(s) > 0 {
			r, n := utf8.DecodeLastRuneInString(s)
			if !match(r) {
				break
			}
			s = s[:len(s)-n]
		}
	}
	return StripOut{Text: s}
}
