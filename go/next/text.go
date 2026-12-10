package next

import (
	"math/big"
	"path/filepath"
	"regexp"
	"strings"

	"adrlint/recordfs"
	"adrlint/textx"
)

// The name and title patterns of adr-next (107, 361, 892, 1078, 1115, 1202) and the corpus-text quoting of shown()
// (397-417). Lookarounds are written as signoff.go writes them: a lookbehind is a check of the rune before, a lookahead
// ending an alternative its consuming form.
var (
	// TID_RE: (?<!\w)T\d+(?!\w)
	tidRE = newPattern("TID_RE", false, alt{afterNotWord, `T{D}+`, notIn(`{w}`)})
	// TASK_TITLE_ID: ^#\s+(?:Task\s+)?\S*?(T\d+)\b. After \d, \b is (?!\w).
	taskTitleID = newPattern("TASK_TITLE_ID", false, alt{atTextStart, `#{S}+(?:Task{S}+)?[^{s}]*?(T{D}+)`, notIn(`{w}`)})
	// TASK_RECORD: ^#\s+(?:Task\s+)?ADR[-\s]?0*(\d{1,4})[-/]T\d+\b, re.I
	taskRecord = newPattern("TASK_RECORD", true, alt{atTextStart, `#{S}+(?:Task{S}+)?ADR[-{s}]?0*({D}{1,4})[-/]T{D}+`, notIn(`{w}`)})
	// QUALIFIED_DEP: ^ADR[-\s]?0*(?P<number>\d{1,4})[-/](?P<task>T\d+)$, re.I
	qualifiedDep = newPattern("QUALIFIED_DEP", true, alt{atTextStart, `ADR[-{s}]?0*({D}{1,4})[-/](T{D}+)`, dollar})
	// RECORD_NUMBER: (?!\d{4}-\d{2}-\d{2})(?:adr[-_]?)?0*(\d{1,4})\b, re.I; the leading lookahead is dateAhead.
	recordNumberRE = newPattern("RECORD_NUMBER", true, alt{atTextStart, `(?:adr[-_]?)?0*({D}{1,4})`, notIn(`{w}`)})
	dateAhead      = regexp.MustCompile(`^[` + textx.DigitClass + `]{4}-[` + textx.DigitClass + `]{2}-[` + textx.DigitClass + `]{2}`)
	// (?<![A-Za-z])ADR(?![A-Za-z]), re.I (blockers)
	adrWord = newPattern("ADR word", true, alt{afterNotAZ, `ADR`, notAZ})

	backtickToken = regexp.MustCompile("`([^`]+)`")
	goalHash      = regexp.MustCompile(`^#[` + textx.SpaceClass + `]+`)
	statusLine    = regexp.MustCompile(`(?m)^\*{0,2}Status:?\*{0,2}[ \t]*:?[ \t]*(.+)$`)
	acceptanceRE  = regexp.MustCompile(`(?i)acceptance`)
	preambleRE    = regexp.MustCompile(`^(?:set[` + textx.SpaceClass + `]+[-+][A-Za-z]+|cd[` + textx.SpaceClass + `]+[^` +
		textx.SpaceClass + `]+|export[` + textx.SpaceClass + `]+[^` + textx.SpaceClass + `]+=|#)`)

	unsafeRE   = regexp.MustCompile(`[\x00-\x1f\x7f-\x{9f}\x{200b}-\x{200f}\x{202a}-\x{202e}\x{2060}-\x{2069}\x{feff}]`)
	sequenceRE = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x00-\x1f\x7f]*(?:\x07|\x1b\\)`)
	shlexSafe  = regexp.MustCompile(`^[a-zA-Z0-9_@%+=:,./-]+$`)
)

// recordNumber is RECORD_NUMBER.match(name) (or .fullmatch with full) and int() of its group.
func recordNumber(name string, full bool) (int, bool) {
	if dateAhead.MatchString(name) {
		return 0, false
	}
	in := SearchIn{Text: name}
	m := recordNumberRE.MatchAt(in)
	if full {
		m = recordNumberRE.FullMatch(in)
	}
	if !m.Found {
		return 0, false
	}
	return pyInt(m.Group(1)), true
}

// pyInt is int() of a string of Unicode decimal digits that fits an int.
func pyInt(digits string) int { return int(pyBigInt(digits).Int64()) }

func pyBigInt(digits string) *big.Int {
	if v := textx.Int(textx.IntIn{Digits: digits}); v.OK {
		return v.Value
	}
	return new(big.Int)
}

func pyStrip(s string) string { return textx.Strip(textx.StripIn{Text: s}).Text }
func pyStripChars(s, cut string) string {
	return textx.Strip(textx.StripIn{Text: s, Cutset: cut, Explicit: true}).Text
}
func pyLower(s string) string   { return textx.Lower(textx.LowerIn{Text: s}).Text }
func pyUpper(s string) string   { return textx.Upper(textx.UpperIn{Text: s}).Text }
func pySplit(s string) []string { return strings.FieldsFunc(s, textx.IsSpace) } // str.split()

// pastMD is _past_md: the name without the whitespace and dots after its last other character.
func pastMD(name string) string {
	return strings.TrimRightFunc(name, func(r rune) bool { return r == '.' || textx.IsSpace(r) })
}

// universalNewlines is Python's text-mode read: CRLF and CR become LF.
func universalNewlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// shown is shown(value, limit): corpus text made safe to print, one line, bounded.
func shown(value string, limit int) string {
	clean := strings.Join(pySplit(unsafeRE.ReplaceAllString(sequenceRE.ReplaceAllString(value, ""), " ")), " ")
	if textx.Len(clean) > limit {
		clean = textx.Slice(clean, 0, limit-1) + "…"
	}
	return strings.NewReplacer("«", "‹", "»", "›", "<", "‹", ">", "›").Replace(clean)
}

// quoted is quoted(value): shown, marked as the task file's words.
func quoted(value string) string { return "«" + shown(value, 160) + "»" }

// shlexQuote is shlex.quote.
func shlexQuote(s string) string {
	if s == "" {
		return "''"
	}
	if shlexSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// The pathlib spellings, through recordfs.
func pyPath(s string) string    { return filepath.ToSlash(recordfs.PyPath(recordfs.PathIn{Path: s}).Path) }
func pyName(p string) string    { return recordfs.PyName(recordfs.PathIn{Path: p}).Path }
func pyParent(p string) string  { return recordfs.PyParent(recordfs.PathIn{Path: p}).Path }
func pyStem(name string) string { return recordfs.PyStem(recordfs.PathIn{Path: name}).Path }
func pyJoin(a, b string) string {
	return filepath.ToSlash(recordfs.PyJoin(recordfs.JoinIn{A: a, B: b}).Path)
}
func withSuffix(p, s string) string {
	return recordfs.WithSuffix(recordfs.WithSuffixIn{Path: p, Suffix: s}).Path
}
