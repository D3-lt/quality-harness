package task

import (
	"regexp"
	"strings"

	"adrlint/textx"
)

// RestsState says what **Rests-on:** gave: no header, a list of names (possibly none), or an unreadable value.
type RestsState int

const (
	RestsAbsent RestsState = iota
	RestsList
	RestsUnreadable
)

var (
	restsHeader = regexp.MustCompile(`(?m)^\*\*Rests-on:\*\*(.*)$`)
	codeSpanRe  = regexp.MustCompile("`([^`]*)`")
)

// restsOn is rests_on(text) (adr-lint 3990).
func restsOn(text string) (RestsState, []string) {
	m := restsHeader.FindStringSubmatch(text)
	if m == nil {
		return RestsAbsent, nil
	}
	value := pyStrip(m[1])
	if value == "" {
		return RestsUnreadable, nil
	}
	if startsNone(value) {
		return RestsList, []string{}
	}
	if strings.Count(value, "`")%2 == 1 {
		return RestsUnreadable, nil
	}
	var names, rest []string
	position := 0
	for _, loc := range codeSpanRe.FindAllStringSubmatchIndex(value, -1) {
		rest = append(rest, value[position:loc[0]])
		names = append(names, pyStrip(value[loc[2]:loc[3]]))
		position = loc[1]
	}
	rest = append(rest, value[position:])
	for _, p := range strings.Split(strings.Join(rest, ","), ",") {
		names = append(names, pyStrip(p))
	}
	out := []string{}
	for _, n := range names {
		if n == "" || n[0] == '<' || n[0] == '(' {
			continue
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return RestsUnreadable, nil
	}
	return RestsList, out
}

// startsNone is re.match(r"none\b", v, re.I).
func startsNone(v string) bool {
	return len(v) >= 4 && strings.EqualFold(v[:4], "none") && !wordAt(v, 4)
}

// namesACheck is names_a_check(value) (adr-lint 1348): whether a Blocked-on offers a way to check the event.
func namesACheck(value string) bool {
	text := pyStrip(value)
	if text == "" {
		return false
	}
	for _, loc := range observerRe.FindAllStringIndex(text, -1) {
		if !wordBefore(text, loc[0]) {
			return true
		}
	}
	for _, run := range []int{3, 2, 1} {
		fence := strings.Repeat("`", run)
		first := strings.Index(text, fence)
		if first != -1 {
			if rest := strings.Index(text[first+run:], fence); rest != -1 && pyStrip(text[first+run:first+run+rest]) != "" {
				return true
			}
		}
	}
	text = strings.TrimRight(text, ".,;: ")
	if !strings.HasSuffix(text, ")") {
		return false
	}
	depth := 0
	for i := len(text) - 1; i >= 0; i-- {
		switch text[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				inner := pyStrip(text[i+1 : len(text)-1])
				if inner == "" {
					return false
				}
				for _, r := range inner {
					if textx.IsSpace(r) {
						return true
					}
				}
				return false
			}
		}
	}
	return false
}

var observerRe = regexp.MustCompile(`(?i)(?:checked|confirmed|observed) by:`)
