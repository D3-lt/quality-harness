package textx

import (
	"strings"
	"unicode/utf8"
)

// SplitlinesIn is the text for Splitlines; KeepEnds keeps each break on its line (keepends=True).
type SplitlinesIn struct {
	Text     string
	KeepEnds bool
}

// SplitlinesOut holds the lines without their breaks.
type SplitlinesOut struct{ Lines []string }

// Splitlines is str.splitlines(): eleven break forms, no trailing empty line.
func Splitlines(in SplitlinesIn) SplitlinesOut {
	var lines []string
	s := in.Text
	if len(s) > 0 {
		lines = make([]string, 0, strings.Count(s, "\n")+1)
	}
	start := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\v', '\f', 0x1C, 0x1D, 0x1E, 0x85, 0x2028, 0x2029:
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				n = 2
			}
		default:
			i += n
			continue
		}
		end := i
		if in.KeepEnds {
			end = i + n
		}
		lines = append(lines, s[start:end])
		i += n
		start = i
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return SplitlinesOut{Lines: lines}
}

// Line is one line of SplitLines: Start and End are code-point offsets.
type Line struct {
	Text       string
	Start, End int
}

// SplitLinesIn is the text for SplitLines.
type SplitLinesIn struct{ Text string }

// SplitLinesOut holds the lines with their offsets.
type SplitLinesOut struct{ Lines []Line }

// SplitLines is record.split_lines: only \r\n, \r and \n end a line.
func SplitLines(in SplitLinesIn) SplitLinesOut {
	var lines []Line
	s := in.Text
	if len(s) > 0 {
		lines = make([]Line, 0, strings.Count(s, "\n")+1)
	}
	start, cpStart, cp := 0, 0, 0
	for i := 0; i < len(s); {
		_, n := utf8.DecodeRuneInString(s[i:])
		c := s[i]
		if c != '\n' && c != '\r' {
			i += n
			cp++
			continue
		}
		end := i + 1
		brk := 1
		if c == '\r' && end < len(s) && s[end] == '\n' {
			end++
			brk = 2
		}
		lines = append(lines, Line{Text: s[start:i], Start: cpStart, End: cp + brk})
		i = end
		cp += brk
		start, cpStart = i, cp
	}
	if start < len(s) {
		lines = append(lines, Line{Text: s[start:], Start: cpStart, End: cp})
	}
	return SplitLinesOut{Lines: lines}
}
