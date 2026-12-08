package adr

import (
	"regexp"
	"strings"

	"adrlint/grammar"
	"adrlint/textx"
)

func pyStrip(s string) string { return textx.Strip(textx.StripIn{Text: s}).Text }
func pyLower(s string) string { return textx.Lower(textx.LowerIn{Text: s}).Text }
func clipped(s string, width int) string {
	return textx.Clipped(textx.ClippedIn{Text: s, Width: width}).Text
}

// TitleLineIn is the whole text of a record.
type TitleLineIn struct{ Text string }

// TitleLineOut: Found false is Python's None.
type TitleLineOut struct {
	Line  string
	Found bool
}

var headingLine = regexp.MustCompile(`^\x{FEFF}?#[` + sp + `]`)

// TitleLine is title_line (record.py 884): the first `# ` heading line outside a leading frontmatter block and outside
// every fence.
func TitleLine(in TitleLineIn) TitleLineOut {
	var lines []string
	for _, l := range textx.SplitLines(textx.SplitLinesIn{Text: in.Text}).Lines {
		lines = append(lines, l.Text)
	}
	head := -1
	if c := grammar.FrontmatterClose(grammar.FrontmatterCloseIn{Lines: lines}); c.Found {
		head = c.Index
	}
	for _, nl := range grammar.UnfencedNumbered(grammar.UnfencedIn{Lines: lines, Document: true}).Lines {
		if nl.Index <= head {
			continue
		}
		if headingLine.MatchString(nl.Line) {
			return TitleLineOut{Line: nl.Line, Found: true}
		}
	}
	return TitleLineOut{}
}

// NumbersIn: the file name (Path(adr_path).name) and the record's text.
type NumbersIn struct{ Name, Text string }

// NumbersOut is adr_numbers' pair; a Have flag false is Python's None.
type NumbersOut struct {
	NameN, TitleN       int
	HaveName, HaveTitle bool
}

var (
	// DATE_SHAPED_RE (record.py 746); DECIMAL_DIGIT is read as Python's `\d`.
	dateShaped = regexp.MustCompile(`^[` + textx.DigitClass + `]{4}[-_.][` + textx.DigitClass + `]{1,2}[-_.]`)
	// RECORD_FILE_RE (record.py 736), re.I: the digit run is 1..4 and must be followed by a separator.
	recordFile = regexp.MustCompile(`(?i)^(?:adr[-_]?)?([` + textx.DigitClass + `]{1,4})[-._]`)
	// _TITLE_NUMBER_RE (adr-lint 6849), re.I, without its closing `\b`, which titleDigits checks.
	titleNumber = regexp.MustCompile(`(?i)^\x{FEFF}?#[` + sp + `]+ADR[-_ ]?([` + textx.DigitClass + `]{1,4})`)
)

// digitsValue is int() of a run of decimal digits of any script.
func digitsValue(s string) int { return int(textx.Int(textx.IntIn{Digits: s}).Value.Int64()) }

// Numbers is adr_numbers (adr-lint 6852): the number the file name gives and the one the title gives.
func Numbers(in NumbersIn) NumbersOut {
	var out NumbersOut
	if t := TitleLine(TitleLineIn{Text: in.Text}); t.Found {
		if loc := titleNumber.FindStringSubmatchIndex(t.Line); loc != nil {
			// `(\d{1,4})\b`: the run must end where a non-word character, or the end, follows.
			rest := []rune(t.Line[loc[1]:])
			if len(rest) == 0 || !textx.IsWord(rest[0]) {
				out.TitleN, out.HaveTitle = digitsValue(t.Line[loc[2]:loc[3]]), true
			}
		}
	}
	if dateShaped.MatchString(in.Name) {
		return out
	}
	if m := recordFile.FindStringSubmatch(in.Name); m != nil {
		out.NameN, out.HaveName = digitsValue(m[1]), true
	}
	return out
}

var (
	implementationHeading = regexp.MustCompile(`(?i)^(?:i|ı|İ)mplementat(?:i|ı|İ)on`)
	backtickToken         = regexp.MustCompile("`([^`\n]+)`")
	driveLetter           = regexp.MustCompile(`^[A-Za-z]:`)
	pathShaped            = regexp.MustCompile(`/|\.[A-Za-z0-9]+$`)
)

// ImplementationPathsIn is the whole text of a record.
type ImplementationPathsIn struct{ Text string }

// ImplementationPathsOut holds the paths in first-seen order.
type ImplementationPathsOut struct{ Paths []string }

// ImplementationPaths is implementation_paths (adr-lint 4332): the repository paths the `## Implementation*` sections
// name in backticks; absolute paths are left out.
func ImplementationPaths(in ImplementationPathsIn) ImplementationPathsOut {
	var body []string
	for _, s := range grammar.SectionsOf(grammar.SectionsOfIn{Text: in.Text}).Sections {
		h := pyStrip(s.Heading)
		loc := implementationHeading.FindStringIndex(h)
		if loc == nil {
			continue
		}
		if rest := []rune(h[loc[1]:]); len(rest) > 0 && textx.IsWord(rest[0]) {
			continue
		}
		body = append(body, s.Lines...)
	}
	var out ImplementationPathsOut
	seen := map[string]bool{}
	for _, m := range backtickToken.FindAllStringSubmatch(strings.Join(body, "\n"), -1) {
		token := strings.TrimPrefix(pyStrip(m[1]), "./")
		token = strings.TrimRight(strings.ReplaceAll(token, "\\", "/"), "/")
		if token == "" || strings.Contains(token, " ") || strings.HasPrefix(token, "/") || driveLetter.MatchString(token) {
			continue
		}
		if !pathShaped.MatchString(token) || seen[token] {
			continue
		}
		seen[token] = true
		out.Paths = append(out.Paths, token)
	}
	return out
}
