package rows

import (
	"regexp"
	"strings"

	"adrlint/textx"
)

// py turns a Python pattern's classes into RE2: {S} is `\s` (outside a class), {s} the inside of one, {D} is
// `\d`, {$} is Python's `$` (end, or before a final newline). Python's \s and \d are Unicode; RE2's are ASCII.
func py(pattern string) string {
	return strings.NewReplacer(
		"{S}", "["+textx.SpaceClass+"]",
		"{s}", textx.SpaceClass,
		"{D}", "["+textx.DigitClass+"]",
		"{$}", `\n?\z`,
	).Replace(pattern)
}

// asciiFold writes a literal so RE2 folds ASCII only: Go's (?i) also folds U+017F and U+212A, Python's re.I|re.A does not.
func asciiFold(word string) string {
	var b strings.Builder
	for _, r := range word {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteString("[" + string(r) + string(r-32) + "]")
		case r >= 'A' && r <= 'Z':
			b.WriteString("[" + string(r+32) + string(r) + "]")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return b.String()
}

func foldAll(words ...string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = asciiFold(w)
	}
	return strings.Join(out, "|")
}

var (
	delimiterRow = regexp.MustCompile(py(`^\|?(?:{S}*:?-+:?{S}*\|)+{S}*:?-*:?{S}*{$}`))
	blockStart   = regexp.MustCompile(py(`^(?:>|[-*+](?:{S}|{$})|{D}{1,9}[.)](?:{S}|{$})|(?:\*{S}*){3,}{$}|(?:-{S}*){3,}{$}|(?:_{S}*){3,}{$})`))
	htmlBlock    = regexp.MustCompile(py(`^<(?:(?:` + foldAll("script", "pre", "style", "textarea") + `)(?:[ \t]|>|{$})|!--|\?|![A-Za-z]|!\[` +
		asciiFold("CDATA") + `\[|/?(?:` + foldAll("address", "article", "aside", "base", "basefont", "blockquote", "body", "caption", "center",
		"col", "colgroup", "dd", "details", "dialog", "dir", "div", "dl", "dt", "fieldset", "figcaption", "figure", "footer", "form", "frame",
		"frameset", "head", "header", "hr", "html", "iframe", "legend", "li", "link", "main", "menu", "menuitem", "nav", "noframes", "ol",
		"optgroup", "option", "p", "param", "section", "source", "summary", "table", "tbody", "td", "tfoot", "th", "thead", "title", "tr", "track",
		"ul") + `|[hH][1-6])(?:[ \t]|/?>|{$}))`))
)

// Found is where a row sits in a table: outside any (the zero value), in one whose header names no such
// column (Col -1), or in one with the column at Col.
type Found struct {
	InTable bool
	Col     int
}

// MarshalJSON writes null, -1 or the index, as the fixture holds Python's None, -1 and index.
func (f Found) MarshalJSON() ([]byte, error) {
	if !f.InTable {
		return []byte("null"), nil
	}
	return []byte(itoa(f.Col)), nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

type CellsIn struct{ Line string }
type CellsOut struct{ Cells []string }

// GFMTableCells is gfm_table_cells: the cells of one row, leading and trailing pipe optional, `\|` kept in its cell.
func GFMTableCells(in CellsIn) CellsOut { return CellsOut{Cells: cells(in.Line)} }

func cells(line string) []string {
	stripped := pyStrip(line)
	parts := splitUnescapedPipe(stripped)
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = pyStrip(p)
	}
	if strings.HasPrefix(stripped, "|") {
		out = out[1:]
	}
	if len(out) > 1 && strings.HasSuffix(stripped, "|") && !strings.HasSuffix(stripped, `\|`) {
		out = out[:len(out)-1]
	}
	return out
}

// ScanIn: Column is the header cell to find, lower case; "" means "change". Readme reads a table as the README status check does.
type ScanIn struct {
	Lines  []string
	Column string
	Readme bool
}

type ScanRow struct {
	Index  int
	Line   string
	Found  Found
	Header bool
}
type ScanOut struct{ Rows []ScanRow }

// GFMTableScan is gfm_table_scan.
func GFMTableScan(in ScanIn) ScanOut {
	column := in.Column
	if column == "" {
		column = "change"
	}
	lines := in.Lines
	var rows []ScanRow
	var found Found
	delimiter := false
	for index, line := range lines {
		if delimiter {
			delimiter = false
			continue
		}
		stripped := pyStrip(line)
		if found.InTable && (stripped == "" || blockStart.MatchString(stripped) || htmlBlock.MatchString(stripped)) {
			found = Found{}
		}
		headerRow := false
		if !found.InTable || in.Readme {
			if !found.InTable && !hasUnescapedPipe(stripped) {
				continue
			}
			header := cells(stripped)
			following := ""
			if index+1 < len(lines) {
				following = pyStrip(lines[index+1])
			}
			if delimiterRow.MatchString(following) && (in.Readme || len(cells(following)) == len(header)) {
				col := -1
				for at, cell := range header {
					if pyLower(cell) == column {
						col = at
						break
					}
				}
				found = Found{InTable: true, Col: col}
				headerRow = true
				if in.Readme {
					delimiter = true
					continue
				}
			}
		}
		rows = append(rows, ScanRow{Index: index, Line: line, Found: found, Header: headerRow})
	}
	return ScanOut{Rows: rows}
}

type TableRow struct {
	Line  string
	Found Found
}
type TableRowsOut struct{ Rows []TableRow }

// GFMTableRows is gfm_table_rows: each row's line and its table's column, positions dropped.
func GFMTableRows(in ScanIn) TableRowsOut {
	var out TableRowsOut
	for _, r := range GFMTableScan(in).Rows {
		out.Rows = append(out.Rows, TableRow{Line: r.Line, Found: r.Found})
	}
	return out
}

// GfmRow is the GfmRow namedtuple; Line is the original, unstripped line.
type GfmRow struct {
	Index     int
	Line      string
	Cells     []string
	Found     Found
	Header    bool
	Delimiter bool
}

type RowsIn struct{ Lines []string }
type RowsOut struct{ Rows []GfmRow }

// GFMRows is gfm_rows: the lines GFM reads as table rows.
func GFMRows(in RowsIn) RowsOut {
	var out RowsOut
	for _, r := range GFMTableScan(ScanIn{Lines: in.Lines}).Rows {
		stripped := pyStrip(r.Line)
		if hasUnescapedPipe(stripped) && (r.Found.InTable || strings.HasPrefix(stripped, "|")) {
			out.Rows = append(out.Rows, GfmRow{Index: r.Index, Line: r.Line, Cells: cells(stripped), Found: r.Found,
				Header: r.Header, Delimiter: delimiterRow.MatchString(stripped)})
		}
	}
	return out
}

// GFMDataRows is gfm_data_rows: gfm_rows without delimiter and header rows; with no header at all the first row is the header.
func GFMDataRows(in RowsIn) RowsOut {
	rows := GFMRows(in).Rows
	var data []GfmRow
	anyHeader := false
	for _, r := range rows {
		if r.Header {
			anyHeader = true
		}
		if !r.Delimiter && !r.Header {
			data = append(data, r)
		}
	}
	if !anyHeader && len(data) > 0 {
		data = data[1:]
	}
	return RowsOut{Rows: data}
}
