package adr

import (
	"regexp"
	"strings"

	"adrlint/textx"
)

const (
	sp  = textx.SpaceClass
	nsp = "[^" + textx.SpaceClass + "]"
)

var (
	// SCOPE_BULLET and SCOPE_CONTINUATION (adr-lint 736): `\s`, `\d` and `\S` are Python's Unicode classes.
	scopeBullet       = regexp.MustCompile(`^[` + sp + `]*(?:[-*]|[` + textx.DigitClass + `]+\.)[` + sp + `]+` + nsp)
	scopeContinuation = regexp.MustCompile(`^[` + sp + `]+` + nsp)
	// DISPOSITION_TEXT (adr-lint 828); Python `.` and Go `.` both stop at "\n".
	dispositionText = regexp.MustCompile(`^(?:permanent(?::.*)?|deferred:[` + sp + `]*` + nsp + `.*|external:[` + sp + `]*[^:]+:[` + sp + `]*` + nsp + `.*)$`)
	backtickSpan    = regexp.MustCompile("`[^`]*`")
)

func runeLen(s string) int { return textx.Len(s) }

func lstrip(s string) string { return strings.TrimLeftFunc(s, textx.IsSpace) }

// scopeBullets is scope_bullets (adr-lint 740): each Out of Scope bullet with the indented lines that continue it.
func scopeBullets(lines []string) []string {
	var found []string
	var current *string
	indent := 0
	subtree := -1 // Python None
	for _, line := range lines {
		lead := runeLen(line) - runeLen(lstrip(line))
		if subtree >= 0 && scopeBullet.MatchString(line) && lead > subtree {
			continue
		}
		switch {
		case scopeBullet.MatchString(line):
			if current != nil && lead > indent {
				found = append(found, *current)
				current = nil
				subtree = indent
				continue
			}
			subtree = -1
			if current != nil {
				found = append(found, *current)
			}
			s := pyStrip(line)
			current = &s
			indent = lead
		case current == nil:
			continue
		case pyStrip(line) == "" || !scopeContinuation.MatchString(line):
			found = append(found, *current)
			current = nil
		default:
			s := *current + " " + pyStrip(line)
			current = &s
		}
	}
	if current != nil {
		found = append(found, *current)
	}
	return found
}

// span is disposition_span's answer: the group's inner text and its [start, end) in code points.
type span struct {
	inner      string
	start, end int
}

// startsWord is `re.match(word + r"\b", rs[at:])` for a word that ends in a word character.
func startsWord(rs []rune, at int, word string) bool {
	w := []rune(word)
	if at+len(w) > len(rs) {
		return false
	}
	for i, r := range w {
		if rs[at+i] != r {
			return false
		}
	}
	return at+len(w) == len(rs) || !textx.IsWord(rs[at+len(w)])
}

// dispositionSpan is disposition_span (adr-lint 435): the balanced `(permanent…)`, `(deferred…)` or `(external…)`
// group, scanned by paren depth; an opening inside a code span is a mention and is skipped.
func dispositionSpan(text string) (span, bool) {
	rs := []rune(text)
	var spans [][2]int
	for _, loc := range backtickSpan.FindAllStringIndex(text, -1) {
		spans = append(spans, [2]int{runeLen(text[:loc[0]]), runeLen(text[:loc[1]])})
	}
	for at, r := range rs {
		if r != '(' {
			continue
		}
		if !(startsWord(rs, at+1, "permanent") || startsWord(rs, at+1, "deferred") || startsWord(rs, at+1, "external")) {
			continue
		}
		inside := false
		for _, s := range spans {
			inside = inside || (s[0] < at && at < s[1]-1)
		}
		if inside {
			continue
		}
		depth := 0
		for i := at; i < len(rs); i++ {
			if rs[i] == '(' {
				depth++
			} else if rs[i] == ')' {
				depth--
				if depth == 0 {
					return span{string(rs[at+1 : i]), at, i + 1}, true
				}
			}
		}
	}
	return span{}, false
}

// closesTheLine is closes_the_line (adr-lint 806): only ` \t.,;:` may follow the group.
func closesTheLine(text string, end int) bool {
	return strings.Trim(string([]rune(text)[end:]), " \t.,;:") == ""
}

// carriesADisposition is _carries_a_disposition (adr-lint 832).
func carriesADisposition(bullet string) bool {
	s, ok := dispositionSpan(bullet)
	return ok && closesTheLine(bullet, s.end) && dispositionText.MatchString(s.inner)
}

// startsPermanent is `re.match(r"^permanent\b", inner)`.
func startsPermanent(inner string) bool { return startsWord([]rune(inner), 0, "permanent") }
