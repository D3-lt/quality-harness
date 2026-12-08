package rows

import (
	"regexp"
	"strings"

	"adrlint/grammar"
	"adrlint/textx"
)

// record_status and its readers (record.py 786-860, 1169-1313).

const edgeSpace = textx.EdgeSpace

var (
	statusLine   = regexp.MustCompile(`^ {0,3}\*{0,2}[Ss][Tt][Aa][Tt][Uu][Ss](?::\*{0,2}|\*{0,2}:)[ \t]*([^\r\n]*)\n?\z`)
	statusBullet = regexp.MustCompile(`^ {0,3}[*-][ \t]+\*{0,2}[Ss][Tt][Aa][Tt][Uu][Ss](?::\*{0,2}|\*{0,2}:)[ \t]*([^\r\n]*)\n?\z`)
	statusMarkup = regexp.MustCompile("[*_`]")
	statusKinds  = map[string]string{"accepted": "governing", "active": "governing", "proposed": "pending", "draft": "pending", "superseded": "graveyard", "withdrawn": "graveyard", "rejected": "graveyard", "deprecated": "graveyard"}
)

// The fence, frontmatter and section walks are package grammar's; these are the forms the readers use.

func frontmatterClose(lines []string) (int, bool) {
	c := grammar.FrontmatterClose(grammar.FrontmatterCloseIn{Lines: lines})
	return c.Index, c.Found
}

func unfencedNumbered(lines []string, document bool) []grammar.NumberedLine {
	return grammar.UnfencedNumbered(grammar.UnfencedIn{Lines: lines, Document: document}).Lines
}

func heading(line string) (string, bool) {
	h := grammar.Heading(grammar.HeadingIn{Line: line})
	return h.Text, h.OK
}

// indentColumns is indent_columns: a tab advances to the next multiple of four.
func indentColumns(line string) int {
	col := 0
	for _, r := range line {
		if r == ' ' {
			col++
		} else if r == '\t' {
			col += 4 - col%4
		} else {
			break
		}
	}
	return col
}

// ---- the status readers -----------------------------------------------------------------------------------

func frontmatterValue(value string) string {
	return grammar.FrontmatterValue(grammar.FrontmatterValueIn{Value: value}).Value
}

type statusLineItem struct{ Label, Value string } // Label "label" or "bullet"

// statusLines is _status_lines: every Status label, and the first bullet above the first heading.
func statusLines(text string) []statusLineItem {
	lines := splitLines(text)
	head, hasBlock := frontmatterClose(lines)
	above, bulletSeen := true, false
	var out []statusLineItem
	for _, nl := range unfencedNumbered(lines, true) {
		inBlock := hasBlock && 0 < nl.Index && nl.Index < head
		if inBlock && (strings.HasPrefix(nl.Line, " ") || strings.HasPrefix(nl.Line, "\t")) {
			continue
		}
		if m := statusLine.FindStringSubmatch(nl.Line); m != nil {
			value := m[1]
			if inBlock {
				value = frontmatterValue(value)
			}
			out = append(out, statusLineItem{"label", trimSet(statusMarkup.ReplaceAllString(value, ""), edgeSpace)})
			continue
		}
		if _, isHeading := heading(nl.Line); above && isHeading {
			above = false
		} else if above && !bulletSeen {
			if m := statusBullet.FindStringSubmatch(nl.Line); m != nil {
				bulletSeen = true
				out = append(out, statusLineItem{"bullet", trimSet(statusMarkup.ReplaceAllString(m[1], ""), edgeSpace)})
			}
		}
	}
	return out
}

type StatusIn struct{ Text string }

// StatusOut: Found false is Python's None (a record with no Status); Value "" is a Status that says nothing.
// Source is "inline" or "section".
type StatusOut struct {
	Value  string
	Found  bool
	Source string
}

// RecordStatus is record_status.
func RecordStatus(in StatusIn) StatusOut {
	bullet, haveBullet := "", false
	for _, it := range statusLines(in.Text) {
		if it.Label == "label" {
			return StatusOut{it.Value, true, "inline"}
		}
		if !haveBullet {
			bullet, haveBullet = it.Value, true
		}
	}
	if haveBullet {
		return StatusOut{bullet, true, "inline"}
	}
	if s := StatusSection(in); s.Found {
		return StatusOut{s.Value, true, "section"}
	}
	return StatusOut{}
}

type LabelsOut struct{ Labels []string }

// StatusLabels is status_labels: every Status label value, in order.
func StatusLabels(in StatusIn) LabelsOut {
	var out LabelsOut
	for _, it := range statusLines(in.Text) {
		if it.Label == "label" {
			out.Labels = append(out.Labels, it.Value)
		}
	}
	return out
}

type SectionOut struct {
	Value string
	Found bool
}

// StatusSection is status_section: the first readable line of the last `## Status` section.
func StatusSection(in StatusIn) SectionOut {
	var lines []string
	found := false
	for _, s := range grammar.Scan(grammar.ScanIn{Text: in.Text}).Sections {
		if pyLower(s.Heading) == "status" {
			lines, found = s.Lines, true
		}
	}
	if !found {
		return SectionOut{}
	}
	first := ""
	for _, nl := range unfencedNumbered(lines, false) {
		if t := trimSet(nl.Line, edgeSpace); t != "" && indentColumns(nl.Line) < 4 {
			first = t
			break
		}
	}
	return SectionOut{Value: trimSet(statusMarkup.ReplaceAllString(first, ""), edgeSpace), Found: true}
}

type WordIn struct{ Value string } // "" is also Python's None
type WordOut struct {
	Word  string
	Found bool
}

// StatusWord is status_word: the leading run of letters and digits of the value, lower-cased.
func StatusWord(in WordIn) WordOut {
	s := trimSet(in.Value, edgeSpace)
	end := 0
	for i, r := range s {
		if !isPyWord(r) {
			break
		}
		end = i + len(string(r))
	}
	if end == 0 {
		return WordOut{}
	}
	return WordOut{Word: pyLower(s[:end]), Found: true}
}

type KindOut struct {
	Kind  string // governing, pending, graveyard, or "" for None
	Found bool
}

// StatusKind is status_kind.
func StatusKind(in WordIn) KindOut {
	w := StatusWord(in)
	k, ok := statusKinds[w.Word]
	return KindOut{Kind: k, Found: w.Found && ok}
}
