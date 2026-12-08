package task

import (
	"regexp"
	"strings"

	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/textx"
)

// sp is `\s` of Python's re for str patterns.
const sp = `\t\n\v\f\r\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

func pyStrip(s string) string { return textx.Strip(textx.StripIn{Text: s}).Text }
func pyLower(s string) string { return textx.Lower(textx.LowerIn{Text: s}).Text }
func pyUpper(s string) string { return textx.Upper(textx.UpperIn{Text: s}).Text }
func splitlines(s string) []string {
	return textx.Splitlines(textx.SplitlinesIn{Text: s}).Lines
}
func clipped(s string, width int) string {
	return textx.Clipped(textx.ClippedIn{Text: s, Width: width}).Text
}
func runeLen(s string) int { return textx.Len(s) }

func reMust(parts ...string) *regexp.Regexp { return regexp.MustCompile(strings.Join(parts, "")) }

// wordAt: the rune starting at s[i:] is a \w.
func wordAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	for _, r := range s[i:] {
		return textx.IsWord(r)
	}
	return false
}

// wordBefore: the rune ending at s[:i] is a \w.
func wordBefore(s string, i int) bool {
	if i <= 0 {
		return false
	}
	rs := []rune(s[:i])
	return textx.IsWord(rs[len(rs)-1])
}

// hasWord is re.search(r"\bWORD\b", s) for a literal ASCII word, folding case when fold is set.
func hasWord(s, word string, fold bool) bool {
	return findWord(s, []string{word}, fold) >= 0
}

// findWord is the first start of one of the words with \b on both sides, or -1. Words are tried at each start in order.
func findWord(s string, words []string, fold bool) int {
	for i := 0; i < len(s); i++ {
		if wordBefore(s, i) {
			continue
		}
		for _, w := range words {
			if i+len(w) > len(s) {
				continue
			}
			part := s[i : i+len(w)]
			if (part == w || fold && strings.EqualFold(part, w)) && !wordAt(s, i+len(w)) {
				return i
			}
		}
	}
	return -1
}

// ---- Markdown fences, comments and table cells (adr-lint 588-650) ----

type fenceState struct {
	ch byte
	n  int // 0 = no fence is open
}

func (f fenceState) open() bool { return f.n > 0 }

// markdownFenceState advances one CommonMark backtick/tilde fence and says whether the line is a marker line.
func markdownFenceState(line string, active fenceState) (fenceState, bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return active, false
	}
	ch := line[i]
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	if j-i < 3 {
		return active, false
	}
	cand := fenceState{ch, j - i}
	if !active.open() {
		return cand, true
	}
	if cand.ch == active.ch && cand.n >= active.n && pyStrip(line[j:]) == "" {
		return fenceState{}, true
	}
	return active, false
}

// withoutHTMLComments is the visible part of one line plus the multiline comment state.
func withoutHTMLComments(line string, active bool) (string, bool) {
	var visible strings.Builder
	offset := 0
	for offset < len(line) {
		if active {
			c := strings.Index(line[offset:], "-->")
			if c < 0 {
				return visible.String(), true
			}
			active = false
			offset += c + 3
			continue
		}
		o := strings.Index(line[offset:], "<!--")
		if o < 0 {
			visible.WriteString(line[offset:])
			break
		}
		visible.WriteString(line[offset : offset+o])
		active = true
		offset += o + 4
	}
	return visible.String(), active
}

// markdownTableCells is markdown_table_cells(line, backslash_parity=parity).
func markdownTableCells(line string, parity bool) []string {
	stripped := pyStrip(line)
	var cells []string
	if !parity {
		s := strings.Trim(stripped, "|")
		pos := 0
		for i := 0; i < len(s); i++ {
			if s[i] == '|' && (i == 0 || s[i-1] != '\\') {
				cells = append(cells, pyStrip(s[pos:i]))
				pos = i + 1
			}
		}
		return append(cells, pyStrip(s[pos:]))
	}
	var cell []rune
	backslashes := 0
	for _, c := range stripped {
		if c == '|' && backslashes%2 == 0 {
			cells = append(cells, pyStrip(string(cell)))
			cell, backslashes = nil, 0
			continue
		}
		cell = append(cell, c)
		if c == '\\' {
			backslashes++
		} else {
			backslashes = 0
		}
	}
	cells = append(cells, pyStrip(string(cell)))
	if len(cells) > 0 && cells[0] == "" {
		cells = cells[1:]
	}
	if len(cells) > 0 && cells[len(cells)-1] == "" {
		cells = cells[:len(cells)-1]
	}
	return cells
}

var indentedCodeRe = regexp.MustCompile(`^(?: {4}|\t)`)

// proofMapSections is the fence-aware section view of the explicit v1 task contract.
func proofMapSections(text string) map[string][]string {
	out := map[string][]string{}
	current, have := "", false
	var fence fenceState
	comment := false
	for _, line := range splitlines(text) {
		was := fence.open()
		visible := line
		if !was {
			visible, comment = withoutHTMLComments(line, comment)
		}
		var fenceLine bool
		fence, fenceLine = markdownFenceState(visible, fence)
		heading, isHeading := "", false
		if !fence.open() && !fenceLine && strings.HasPrefix(visible, "## ") {
			rest := visible[3:]
			if rest != "" {
				trimmed := strings.TrimRightFunc(rest, textx.IsSpace)
				if trimmed == "" {
					for _, r := range rest {
						trimmed = string(r)
						break
					}
				}
				heading, isHeading = trimmed, true
			}
		}
		if isHeading {
			current, have = heading, true
			out[current] = []string{}
		} else if have {
			out[current] = append(out[current], visible)
		}
	}
	return out
}

type testsRow struct {
	line   string
	cells  []string
	fenced bool
}

// testsRows is task_tests_rows(secs, proof_map=proofMap): every ## Tests line with its cells split once.
func testsRows(lines []string, proofMap bool) []testsRow {
	rowLines := map[int]bool{}
	for _, r := range rows.GFMRows(rows.RowsIn{Lines: lines}).Rows {
		rowLines[r.Index] = true
	}
	var out []testsRow
	var fence fenceState
	for index, line := range lines {
		was := fence.open()
		var fenceLine bool
		fence, fenceLine = markdownFenceState(line, fence)
		indented := proofMap && indentedCodeRe.MatchString(line)
		var cells []string
		if !indented && rowLines[index] {
			cells = markdownTableCells(line, proofMap)
		}
		out = append(out, testsRow{pyStrip(line), cells, was || fenceLine || indented})
	}
	return out
}

// testsTable is task_tests_table(rows): the one contiguous table headed `Test name`.
func testsTable(rs []testsRow) [][]string {
	var table [][]string
	started := false
	for _, r := range rs {
		if r.fenced {
			if started {
				break
			}
			continue
		}
		if !started {
			if len(r.cells) > 0 && pyLower(r.cells[0]) == "test name" {
				started = true
				table = append(table, r.cells)
			}
			continue
		}
		if len(r.cells) == 0 {
			break
		}
		table = append(table, r.cells)
	}
	return table
}

var firstBacktick = regexp.MustCompile("`([^`]+)`")

// sectionMap is sections_of(text): the last section of a heading wins.
func sectionMap(text string) map[string][]string {
	m := map[string][]string{}
	for _, s := range grammar.SectionsOf(grammar.SectionsOfIn{Text: text}).Sections {
		m[s.Heading] = s.Lines
	}
	return m
}

func headerVal(text, name string) (string, bool) {
	o := grammar.HeaderVal(grammar.HeaderValIn{Text: text, Name: name})
	return o.Value, o.Found
}

func indexOf(xs []string, x string) int {
	for i, y := range xs {
		if y == x {
			return i
		}
	}
	return -1
}
