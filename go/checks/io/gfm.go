package checksio

// GFM table readers (record.py gfm_table_cells, gfm_table_scan, gfm_table_rows). TODO grammar

import (
	"regexp"
	"strings"
)

var (
	delimiterRow   = regexp.MustCompile(`^\|?(?:[` + sp + `]*:?-+:?[` + sp + `]*\|)+[` + sp + `]*:?-*:?[` + sp + `]*$`)
	blockStart     = regexp.MustCompile(`^(?:>|[-*+](?:[` + sp + `]|$)|\p{Nd}{1,9}[.)](?:[` + sp + `]|$)|(?:\*[` + sp + `]*){3,}$|(?:-[` + sp + `]*){3,}$|(?:_[` + sp + `]*){3,}$)`)
	htmlBlockStart = regexp.MustCompile(`^<(?:(?:script|pre|style|textarea)(?:[ \t]|>|$)|!--|\?|![a-z]|!\[cdata\[|/?(?:address|article|aside|base|basefont|blockquote|body|caption|center|col|colgroup|dd|details|dialog|dir|div|dl|dt|fieldset|figcaption|figure|footer|form|frame|frameset|h[1-6]|head|header|hr|html|iframe|legend|li|link|main|menu|menuitem|nav|noframes|ol|optgroup|option|p|param|section|source|summary|table|tbody|td|tfoot|th|thead|title|tr|track|ul)(?:[ \t]|/?>|$))`)
)

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func hasUnescapedPipe(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '|' && (i == 0 || s[i-1] != '\\') {
			return true
		}
	}
	return false
}

func gfmTableCells(line string) []string {
	stripped := pyStrip(line)
	var cells []string
	pos := 0
	for i := 0; i < len(stripped); i++ {
		if stripped[i] == '|' && (i == 0 || stripped[i-1] != '\\') {
			cells = append(cells, pyStrip(stripped[pos:i]))
			pos = i + 1
		}
	}
	cells = append(cells, pyStrip(stripped[pos:]))
	if strings.HasPrefix(stripped, "|") {
		cells = cells[1:]
	}
	if len(cells) > 1 && strings.HasSuffix(stripped, "|") && !strings.HasSuffix(stripped, `\|`) {
		cells = cells[:len(cells)-1]
	}
	return cells
}

// gfmTableLines is gfm_table_rows(lines) with the default column and readme=False: every row's line.
func gfmTableLines(lines []string) []string {
	var rows []string
	found, delimiter := false, false
	for index, line := range lines {
		if delimiter {
			delimiter = false
			continue
		}
		stripped := pyStrip(line)
		if found && (stripped == "" || blockStart.MatchString(stripped) || htmlBlockStart.MatchString(asciiLower(stripped))) {
			found = false
		}
		if !found {
			if !hasUnescapedPipe(stripped) {
				continue
			}
			header := gfmTableCells(stripped)
			following := ""
			if index+1 < len(lines) {
				following = pyStrip(lines[index+1])
			}
			if delimiterRow.MatchString(following) && len(gfmTableCells(following)) == len(header) {
				found = true
			}
		}
		rows = append(rows, line)
	}
	return rows
}
