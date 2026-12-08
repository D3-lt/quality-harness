package rows

import (
	"adrlint/textx"
)

// Python's text rules live in package textx; these are the one-line forms the readers use.

func pyStrip(s string) string { return textx.Strip(textx.StripIn{Text: s}).Text }

// trimSet is str.strip(chars).
func trimSet(s, set string) string {
	return textx.Strip(textx.StripIn{Text: s, Cutset: set, Explicit: true}).Text
}

// isPyWord is `[^\W_]`: alphanumeric, no underscore.
func isPyWord(r rune) bool { return r != '_' && textx.IsWord(r) }

func pyLower(s string) string { return textx.Lower(textx.LowerIn{Text: s}).Text }

func runeCount(s string) int { return textx.Len(s) }

// splitLines is record.split_lines without offsets.
func splitLines(text string) []string {
	var out []string
	for _, l := range textx.SplitLines(textx.SplitLinesIn{Text: text}).Lines {
		out = append(out, l.Text)
	}
	return out
}

// splitUnescapedPipe is re.split(r"(?<!\\)\|", s): a pipe splits unless the byte before it is a backslash,
// even when that backslash is itself escaped (not GFM's counting rule).
func splitUnescapedPipe(s string) []string {
	var out []string
	pos := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '|' && (i == 0 || s[i-1] != '\\') {
			out = append(out, s[pos:i])
			pos = i + 1
		}
	}
	return append(out, s[pos:])
}

// hasUnescapedPipe is _UNESCAPED_PIPE.search(s) is not None.
func hasUnescapedPipe(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '|' && (i == 0 || s[i-1] != '\\') {
			return true
		}
	}
	return false
}
