package checksio

import (
	"regexp"
	"strings"

	"adrlint/grammar/rows"
)

// The Tests table as adr-verify and adr-next read it, and the done-gate's question about the lock.
//
// Words first. TestsTableRows is record.py tests_table_rows: every row GFM reads in the task's `## Tests` section
// (rows.GFMRows, so a row without its leading pipe still counts) that has at least two cells gives one TestRef,
// except a header row (first cell starts "test name", any case), a delimiter-like row (first cell only `-`, `:` and
// spaces, or empty), and a row whose name or file is empty or whose name is a dash (`-` or `—`). A cell is read as
// its first backtick code span when it has one, else as the whole cell, then stripped of Unicode white space; the
// file's backslashes become slashes. LockBlocksDone is lock_blocks_done: LockFindings over the task's own
// Verification Log and Tests rows, advice not asked for, and true when any block comes back.
//
// Invariants: output equals Python's for the same text (testdata/rows/gen.py); neither function reads anything but
// its input and, for the lock, what the World and the TestLookup answer.

// TestsTableRowsIn is tests_table_rows' input: a task file's whole text.
type TestsTableRowsIn struct{ Text string }

// TestsTableRowsOut: the (name, file) rows in table order; nil when there are none.
type TestsTableRowsOut struct{ Rows []TestRef }

var firstCodeSpan = regexp.MustCompile("`([^`]+)`")

func untick(cell string) string {
	if m := firstCodeSpan.FindStringSubmatch(cell); m != nil {
		cell = m[1]
	}
	return pyStrip(cell)
}

func onlyDelimiterChars(cell string) bool {
	for _, r := range cell {
		if r != '-' && r != ':' && r != ' ' {
			return false
		}
	}
	return true
}

// TestsTableRows is tests_table_rows (record.py 1536).
func TestsTableRows(in TestsTableRowsIn) TestsTableRowsOut {
	var out TestsTableRowsOut
	for _, row := range rows.GFMRows(rows.RowsIn{Lines: section(in.Text, "Tests")}).Rows {
		cells := row.Cells
		if len(cells) < 2 || strings.HasPrefix(strings.ToLower(cells[0]), "test name") || onlyDelimiterChars(cells[0]) {
			continue
		}
		name, rel := untick(cells[0]), untick(cells[1])
		if name != "" && rel != "" && name != "—" && name != "-" {
			out.Rows = append(out.Rows, TestRef{Name: name, Rel: strings.ReplaceAll(rel, "\\", "/")})
		}
	}
	return out
}

// LockBlocksDoneIn is lock_blocks_done's input: the World is the root, Text the task file.
type LockBlocksDoneIn struct {
	World  World
	Lookup TestLookup
	Text   string
}

// LockBlocksDoneOut: Blocks is true when done must be withheld because the lock does not hold.
type LockBlocksDoneOut struct{ Blocks bool }

// LockBlocksDone is lock_blocks_done (record.py 4505).
func LockBlocksDone(in LockBlocksDoneIn) LockBlocksDoneOut {
	out := LockFindings(LockFindingsIn{World: in.World, Lookup: in.Lookup, VLog: section(in.Text, "Verification Log"),
		Tests: TestsTableRows(TestsTableRowsIn{Text: in.Text}).Rows, NoAdvice: true})
	return LockBlocksDoneOut{Blocks: len(out.Blocks) > 0}
}
