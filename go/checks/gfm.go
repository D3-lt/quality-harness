package checks

import "adrlint/grammar/rows"

// The GFM table readers are package rows'; these keep the shapes the checks read.

type gfmRow struct {
	index     int
	line      string
	cells     []string
	header    bool
	delimiter bool
}

type tableRow struct {
	index    int
	line     string
	found    int // header cell index of the wanted column, -1 none
	hasFound bool
	header   bool
}

func gfmTableCells(line string) []string {
	return rows.GFMTableCells(rows.CellsIn{Line: line}).Cells
}

func gfmTableScan(lines []string, column string, readme bool) []tableRow {
	var out []tableRow
	for _, r := range rows.GFMTableScan(rows.ScanIn{Lines: lines, Column: column, Readme: readme}).Rows {
		out = append(out, tableRow{r.Index, r.Line, r.Found.Col, r.Found.InTable, r.Header})
	}
	return out
}

func toGfmRows(rs []rows.GfmRow) []gfmRow {
	var out []gfmRow
	for _, r := range rs {
		out = append(out, gfmRow{r.Index, r.Line, r.Cells, r.Header, r.Delimiter})
	}
	return out
}

func gfmRows(lines []string) []gfmRow {
	return toGfmRows(rows.GFMRows(rows.RowsIn{Lines: lines}).Rows)
}

func gfmDataRows(lines []string) []gfmRow {
	return toGfmRows(rows.GFMDataRows(rows.RowsIn{Lines: lines}).Rows)
}
