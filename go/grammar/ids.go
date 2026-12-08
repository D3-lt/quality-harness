package grammar

import (
	"regexp"
	"strings"

	"adrlint/textx"
)

func isASCIIAlnum(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

type WordTIDsIn struct{ Text string }
type WordTIDsOut struct{ IDs []string }

// WordTIDs is re.findall(r"(?<!\w)T\d+(?!\w)", s): case-sensitive T, Unicode digits.
func WordTIDs(in WordTIDsIn) WordTIDsOut {
	rs := []rune(in.Text)
	var out []string
	for i := 0; i < len(rs); {
		if rs[i] != 'T' || (i > 0 && textx.IsWord(rs[i-1])) {
			i++
			continue
		}
		j := i + 1
		for j < len(rs) && textx.IsDigit(rs[j]) {
			j++
		}
		if j == i+1 || (j < len(rs) && textx.IsWord(rs[j])) {
			i++
			continue
		}
		out = append(out, string(rs[i:j]))
		i = j
	}
	return WordTIDsOut{out}
}

// stemTID is _STEM_TASK_ID.search: `(?<![A-Za-z0-9])T\d+(?![A-Za-z0-9])`, re.I, with
// backtracking over the digit run.
func stemTID(s string) (string, bool) {
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] != 'T' && rs[i] != 't' || (i > 0 && isASCIIAlnum(rs[i-1])) {
			continue
		}
		j := i + 1
		for j < len(rs) && textx.IsDigit(rs[j]) {
			j++
		}
		for e := j; e > i+1; e-- {
			if e == len(rs) || !isASCIIAlnum(rs[e]) {
				return string(rs[i:e]), true
			}
		}
	}
	return "", false
}

type IDMatchesIn struct{ ID, Stem string }
type IDMatchesOut struct{ Matches bool }

// IDMatches is id_matches(tid, stem).
func IDMatches(in IDMatchesIn) IDMatchesOut {
	m, ok := stemTID(in.Stem)
	return IDMatchesOut{ok && textx.Upper(textx.UpperIn{Text: m}).Text == textx.Upper(textx.UpperIn{Text: in.ID}).Text}
}

var qualifiedDep = regexp.MustCompile(`(?i)^ADR[-` + textx.SpaceClass + `]?0*\p{Nd}{1,4}[-/]T\p{Nd}+$`)

type SplitDependenciesIn struct{ Value string }
type SplitDependenciesOut struct{ Qualified, Local []string }

// SplitDependencies is split_dependencies: the comma parts that name an ADR task, and the rest.
func SplitDependencies(in SplitDependenciesIn) SplitDependenciesOut {
	var out SplitDependenciesOut
	v := strings.ToLower(textx.Strip(textx.StripIn{Text: in.Value}).Text)
	if in.Value == "" || v == "none" || v == `"none"` {
		return out
	}
	for _, p := range strings.Split(in.Value, ",") {
		part := textx.Strip(textx.StripIn{Text: p}).Text
		if part == "" {
			continue
		}
		if qualifiedDep.MatchString(part) {
			out.Qualified = append(out.Qualified, part)
		} else {
			out.Local = append(out.Local, part)
		}
	}
	return out
}

var conflictMarker = regexp.MustCompile(`^(?:(?:<{7}|\|{7}|>{7})(?:[ \t].*)?|={7})$`)

type ConflictMarkersIn struct{ Text string }
type ConflictMarkersOut struct{ Lines []int } // 1-based; empty unless a `<<<<<<<` has a later `>>>>>>>` outside fences

// ConflictMarkers lists the merge-conflict marker lines of a record that holds a real conflict.
func ConflictMarkers(in ConflictMarkersIn) ConflictMarkersOut {
	type mark struct {
		n      int
		kind   byte
		fenced bool
	}
	var found []mark
	var fence fenceState
	inFence := false
	for i, line := range textx.SplitLines(textx.SplitLinesIn{Text: in.Text}).Lines {
		lineno := i + 1
		m := conflictMarker.MatchString(line.Text)
		if !inFence {
			if f, ok := opened(line.Text); ok {
				fence, inFence = f, true
			} else if m {
				found = append(found, mark{lineno, line.Text[0], false})
			}
		} else {
			if m {
				found = append(found, mark{lineno, line.Text[0], true})
			}
			if closes(line.Text, fence) {
				inFence = false
			}
		}
	}
	for idx, f := range found {
		if f.kind != '<' {
			continue
		}
		for _, c := range found[idx+1:] {
			if c.kind == '>' {
				if !(f.fenced && c.fenced) {
					var out []int
					for _, x := range found {
						out = append(out, x.n)
					}
					return ConflictMarkersOut{out}
				}
				break
			}
		}
	}
	return ConflictMarkersOut{}
}
