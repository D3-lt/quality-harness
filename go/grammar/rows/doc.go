// Package rows reads the ROW grammars of a record: the Markdown tables, the Verification Log and Mutation Log
// rows, the Status of a record, and the sha and date fields of a log row. It is the Go port of record.py
// 1409-1523 (gfm_table_cells, gfm_table_scan, gfm_table_rows, gfm_rows, gfm_data_rows), record.py 1169-1313
// (record_status, status_labels, status_section, status_word, status_kind), record.py 3763-3790 and 4114
// (sha_fits, row_sha, row_date_problem), and of the field and row regexes of plugin/bin/adr-lint 151-340 and 430
// (SHA_FIELD, COVERS_FIELD, MS_FIELD, STEPS_FIELD, TEST_LOCK_FIELD, MLOG_TOOL_ARM, MLOG_HUMAN_ARM, MLOG_RE,
// MLOG_HUMAN_RE, MLOG_DIGEST_RE, VLOG_RE, VLOG_DIGEST_RE, VLOG_TIMED_RE, VLOG_LEGACY_RE).
//
// Words first (what the package is for, in the pipe of docs/port/00-index.md section 2):
//
//	lines of a section  ->  rows (table cells, found column)      pure T, no outside call
//	one log row         ->  which grammar it fits, its named fields   pure T
//	text of a record    ->  its Status (value, where it was read)     pure T
//	a row, a date       ->  why the date cannot be one adr-verify wrote   pure T + a Clock passed in
//
// Why: every check of adr-lint reads a row through one of these, so one wrong cell, one regex that accepts a
// Unicode digit where another refuses it, or one status read from a fenced example is a finding in the wrong
// place. The port keeps Python's answers byte for byte; the fixture (testdata/cases.json.gz, made by
// testdata/gen.py from the Python functions over this repository's own records) decides.
//
// Invariants kept from Python, each proved by the fixture:
//   - `\s` and what str.strip() removes are one set, `\d` and the digits int() reads are one set, `[^\W_]` is
//     textx.IsWord without the underscore; all are Python's Unicode (package textx), not Go's.
//   - `$` matches before a final newline, so every row grammar ends in `\n?\z`, not `$`.
//   - A table "found" is three-valued: outside a table, in a table with no column named so (-1), or the column.
//   - Lookarounds are not RE2: `(?<!\\)\|` is a byte scan, and the code-span arms of MLOG_HUMAN_ARM, whose
//     `(?!`)` and `(?!“)` are lookaheads, are rewritten to the same language without them (codeSpan).
//   - Boundaries take one input struct and return one output struct; the clock is passed in.
//
// Text rules come from package textx, the fence, frontmatter and section walks from package grammar, and today from
// corpus.Env. Nothing here reads a file, the environment or the clock directly.
package rows
