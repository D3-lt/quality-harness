package testlookup

import (
	"strings"

	"adrlint/textx"
)

type ScanIn struct {
	Text string
	// HashComments blanks `#` to end of line, except `#[`.
	HashComments bool
	// Swift keeps the Swift Testing macros #expect and #require as code.
	Swift bool
}

type ScanOut struct{ Text string }

func isAlnumRune(r rune) bool { return r != '_' && textx.IsWord(r) }

func hasRunePrefix(rs []rune, prefix string) bool {
	p := []rune(prefix)
	if len(rs) < len(p) {
		return false
	}
	for i, r := range p {
		if rs[i] != r {
			return false
		}
	}
	return true
}

// ScanCodeOnly is scan_code_only: comments and string literals become spaces in ONE pass, same
// length as the input (one output character per input character), newlines kept.
func ScanCodeOnly(in ScanIn) ScanOut {
	text := []rune(in.Text)
	var b strings.Builder
	const (
		code = iota
		lineComment
		blockComment
		rawString
		quote
	)
	state, quoteCh, escaped := code, rune(0), false
	nl := func(c rune) rune {
		if c == '\n' {
			return '\n'
		}
		return ' '
	}
	for i := 0; i < len(text); {
		c := text[i]
		var pair string
		if i+1 < len(text) {
			pair = string(text[i : i+2])
		} else {
			pair = string(text[i:])
		}
		switch state {
		case code:
			if pair == "//" {
				b.WriteString("  ")
				state = lineComment
				i += 2
				continue
			}
			if pair == "/*" {
				b.WriteString("  ")
				state = blockComment
				i += 2
				continue
			}
			if in.HashComments && c == '#' && pair != "#[" {
				rest := text[i+1:]
				keep := false
				if in.Swift {
					for _, name := range []string{"expect", "require"} {
						if hasRunePrefix(rest, name) {
							n := len([]rune(name))
							if len(rest) == n || !(isAlnumRune(rest[n]) || rest[n] == '_') {
								keep = true
							}
						}
					}
				}
				if !keep {
					b.WriteByte(' ')
					state = lineComment
					i++
					continue
				}
			}
			switch {
			case c == '"' || c == '\'':
				b.WriteByte(' ')
				state, quoteCh, escaped = quote, c, false
			case c == '`':
				b.WriteByte(' ')
				state = rawString
			default:
				b.WriteRune(c)
			}
		case lineComment:
			b.WriteRune(nl(c))
			if c == '\n' {
				state = code
			}
		case blockComment:
			if pair == "*/" {
				b.WriteString("  ")
				state = code
				i += 2
				continue
			}
			b.WriteRune(nl(c))
		case rawString:
			b.WriteRune(nl(c))
			if c == '`' {
				state = code
			}
		default:
			b.WriteRune(nl(c))
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quoteCh {
				state = code
			}
		}
		i++
	}
	return ScanOut{Text: b.String()}
}
