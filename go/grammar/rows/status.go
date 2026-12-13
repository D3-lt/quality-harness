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

// Keep markup until the winning line is known. A reference such as
// 2026_07_15_new needs its underscores even though classification removes them.
type statusCandidates struct {
	labels               []string
	bullet               string
	hasBullet            bool
	sectionInFrontmatter bool
}

// The first label takes priority even over an earlier bullet. Only StatusLabels needs the rest.
func statusLines(text string, allLabels bool) statusCandidates {
	lines := splitLines(text)
	head, hasBlock := frontmatterClose(lines)
	above := true
	var out statusCandidates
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
			out.labels = append(out.labels, value)
			if !allLabels {
				return out
			}
			continue
		}
		if title, isHeading := heading(nl.Line); isHeading {
			above = false
			if hasBlock && pyLower(title) == "status" {
				out.sectionInFrontmatter = inBlock
			}
		} else if above && !out.hasBullet {
			if m := statusBullet.FindStringSubmatch(nl.Line); m != nil {
				out.bullet, out.hasBullet = m[1], true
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

func cleanStatus(value string) string {
	return trimSet(statusMarkup.ReplaceAllString(value, ""), edgeSpace)
}

func selectedStatus(in StatusIn, document bool) (StatusOut, string) {
	candidates := statusLines(in.Text, false)
	var value, source string
	switch {
	case len(candidates.labels) > 0:
		value, source = candidates.labels[0], "inline"
	case candidates.hasBullet:
		value, source = candidates.bullet, "inline"
	default:
		section := statusSection(in, document && candidates.sectionInFrontmatter)
		if !section.Found {
			return StatusOut{}, ""
		}
		value, source = section.Value, "section"
	}
	return StatusOut{Value: cleanStatus(value), Found: true, Source: source}, value
}

// RecordStatus is record_status.
func RecordStatus(in StatusIn) StatusOut {
	status, _ := selectedStatus(in, false)
	return status
}

// DocumentStatus returns the hook's whole-document reading and its selected
// value before removing Markdown markup, for resolving supersession references.
func DocumentStatus(in StatusIn) (StatusOut, string) {
	return selectedStatus(in, true)
}

type LabelsOut struct{ Labels []string }

// StatusLabels is status_labels: every Status label value, in order.
func StatusLabels(in StatusIn) LabelsOut {
	labels := statusLines(in.Text, true).labels
	for i, value := range labels {
		labels[i] = cleanStatus(value)
	}
	return LabelsOut{Labels: labels}
}

type SectionOut struct {
	Value string
	Found bool
}

// StatusSection is status_section: the first readable line of the last `## Status` section.
func StatusSection(in StatusIn) SectionOut {
	section := statusSection(in, false)
	section.Value = cleanStatus(section.Value)
	return section
}

func statusSection(in StatusIn, inFrontmatter bool) SectionOut {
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
	// The standalone section reader treats its body as Markdown. A hook
	// reading a heading inside frontmatter sees fence markers as literal
	// lines, and the closing delimiter is itself a readable line.
	if !inFrontmatter {
		lines = grammar.UnfencedLines(grammar.UnfencedIn{Lines: lines}).Lines
	}
	for _, line := range lines {
		if t := trimSet(line, edgeSpace); t != "" && indentColumns(line) < 4 {
			return SectionOut{Value: t, Found: true}
		}
	}
	return SectionOut{Found: true}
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
