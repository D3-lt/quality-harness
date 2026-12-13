package grammar

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode/utf8"

	"adrlint/textx"
)

// ---- the shared text helpers: every rule lives in package textx ----

// splitLines is textx.SplitLines (record.split_lines) on a bare text.
func splitLines(text string) []textx.Line {
	return textx.SplitLines(textx.SplitLinesIn{Text: text}).Lines
}

// pyStrip is textx.Strip: str.strip() with no argument.
func pyStrip(s string) string { return textx.Strip(textx.StripIn{Text: s}).Text }

func lineTexts(ls []textx.Line) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.Text
	}
	return out
}

func trimBlankRight(s string) string { return strings.TrimRight(s, " \t") }

// ---- fence grammar ----

type fenceMatch struct {
	indent string
	marker byte // '`' or '~'
	length int
	rest   string
}

// matchFence is _FENCE.match(line): ^([ \t]*)(`{3,}|~{3,})(.*)$ . Python's `.` stops at "\n" and
// `$` also matches before one final "\n", so one trailing "\n" is tolerated and any other is not.
func matchFence(line string) (fenceMatch, bool) {
	body := strings.TrimSuffix(line, "\n")
	if strings.Contains(body, "\n") {
		return fenceMatch{}, false
	}
	i := 0
	for i < len(body) && (body[i] == ' ' || body[i] == '\t') {
		i++
	}
	if i >= len(body) || (body[i] != '`' && body[i] != '~') {
		return fenceMatch{}, false
	}
	j := i
	for j < len(body) && body[j] == body[i] {
		j++
	}
	if j-i < 3 {
		return fenceMatch{}, false
	}
	return fenceMatch{body[:i], body[i], j - i, body[j:]}, true
}

type FenceOpenedIn struct{ Line string }
type FenceOpenedOut struct {
	Opened bool
	Marker byte
	Length int
}

// FenceOpened: a backtick opener whose info string holds a backtick is not an opener.
func FenceOpened(in FenceOpenedIn) FenceOpenedOut {
	m, ok := matchFence(in.Line)
	if !ok || (m.marker == '`' && strings.Contains(m.rest, "`")) {
		return FenceOpenedOut{}
	}
	return FenceOpenedOut{true, m.marker, m.length}
}

type FenceClosesIn struct {
	Line   string
	Marker byte
	Length int
}
type FenceClosesOut struct{ Closes bool }

// FenceCloses: same marker char, at least as long, rest only spaces and tabs.
func FenceCloses(in FenceClosesIn) FenceClosesOut {
	m, ok := matchFence(in.Line)
	return FenceClosesOut{ok && m.marker == in.Marker && m.length >= in.Length && trimBlankRight(m.rest) == ""}
}

type fenceState struct {
	marker byte
	length int
}

func opened(line string) (fenceState, bool) {
	o := FenceOpened(FenceOpenedIn{line})
	return fenceState{o.Marker, o.Length}, o.Opened
}

func closes(line string, f fenceState) bool {
	return FenceCloses(FenceClosesIn{line, f.marker, f.length}).Closes
}

type FenceSafeIn struct{ Line string }
type FenceSafeOut struct{ Line string }

// FenceSafe puts a backslash before the marker of a fence-looking line.
func FenceSafe(in FenceSafeIn) FenceSafeOut {
	m, ok := matchFence(in.Line)
	if !ok {
		return FenceSafeOut{in.Line}
	}
	return FenceSafeOut{in.Line[:len(m.indent)] + "\\" + in.Line[len(m.indent):]}
}

// ---- frontmatter ----

var (
	fmQuoted  = regexp.MustCompile(`\A(?:"([^"]*)"|'([^']*)')(?:[ \t]+#[^\r\n]*)?\z`)
	fmComment = regexp.MustCompile(`[ \t]+#[^\r\n]*\z`)
)

// edgeSpace is _EDGE_SPACE (record.py L804): not the same set as str.strip().
const edgeSpace = " \t\n\v\f\r                 　"

type FrontmatterCloseIn struct{ Lines []string }
type FrontmatterCloseOut struct {
	Found bool
	Index int // 0-based line index of the closing `---` or `...`
}

// FrontmatterClose: lines[0] is `---` (optional BOM, trailing blanks) and a later line is `---` or `...`.
func FrontmatterClose(in FrontmatterCloseIn) FrontmatterCloseOut {
	ls := in.Lines
	if len(ls) == 0 {
		return FrontmatterCloseOut{}
	}
	first := strings.TrimPrefix(ls[0], "\xef\xbb\xbf")
	if !strings.HasPrefix(first, "---") || trimBlankRight(first[3:]) != "" {
		return FrontmatterCloseOut{}
	}
	for i := 1; i < len(ls); i++ {
		l := ls[i]
		if (strings.HasPrefix(l, "---") || strings.HasPrefix(l, "...")) && trimBlankRight(l[3:]) == "" {
			return FrontmatterCloseOut{true, i}
		}
	}
	return FrontmatterCloseOut{}
}

type FrontmatterBlockIn struct{ Text string }
type FrontmatterBlockOut struct {
	Found       bool
	First, Last int // 0-based line indices of the opening and closing lines
}

func FrontmatterBlock(in FrontmatterBlockIn) FrontmatterBlockOut {
	c := FrontmatterClose(FrontmatterCloseIn{lineTexts(splitLines(in.Text))})
	return FrontmatterBlockOut{c.Found, 0, c.Index}
}

type FrontmatterValueIn struct{ Value string }
type FrontmatterValueOut struct{ Value string }

// FrontmatterValue reads a value as YAML writes it: one enclosing quote pair or a trailing ` #` comment dropped.
func FrontmatterValue(in FrontmatterValueIn) FrontmatterValueOut {
	v := strings.Trim(in.Value, edgeSpace)
	if m := fmQuoted.FindStringSubmatchIndex(v); m != nil {
		if m[2] >= 0 {
			return FrontmatterValueOut{v[m[2]:m[3]]}
		}
		return FrontmatterValueOut{v[m[4]:m[5]]}
	}
	return FrontmatterValueOut{fmComment.ReplaceAllString(v, "")}
}

// ---- the walk ----

// Section is one `## ` section: heading, lines without breaks, and rune offsets into the text.
type Section struct {
	Heading   string
	Lines     []string
	Start     int // first character of the heading line
	BodyStart int // just past the heading's line break
	End       int // start of the next unfenced `## ` line, or the text length
}

type ScanIn struct{ Text string }
type ScanOut struct {
	Sections   []Section
	Open       bool   // a fence is still open at the end
	OpenLine   int    // 1-based line of its opener
	OpenOpener string // the opener line
}

// heading is _HEADING `^## (.+?)\s*$` on a line without breaks.
func heading(line string) (string, bool) {
	if !strings.HasPrefix(line, "## ") {
		return "", false
	}
	rest := line[3:]
	if rest == "" {
		return "", false
	}
	_, first := utf8.DecodeRuneInString(rest)
	trimmed := strings.TrimRightFunc(rest, textx.IsSpace)
	if len(trimmed) < first {
		trimmed = rest[:first]
	}
	return trimmed, true
}

// Scan is the one walk: every view below is a view of it.
func Scan(in ScanIn) ScanOut {
	lines := splitLines(in.Text)
	head := -1
	if c := FrontmatterClose(FrontmatterCloseIn{lineTexts(lines)}); c.Found {
		head = c.Index
	}
	var out ScanOut
	var cur *Section
	var fence fenceState
	inFence, openLine, openText := false, 0, ""
	for idx, ln := range lines {
		if !inFence {
			if idx > head {
				if f, ok := opened(ln.Text); ok {
					fence, inFence, openLine, openText = f, true, idx+1, ln.Text
				}
			}
		} else if closes(ln.Text, fence) {
			inFence = false
		}
		var h string
		var isH bool
		if !inFence {
			h, isH = heading(ln.Text)
		}
		if isH {
			if cur != nil {
				cur.End = ln.Start
				out.Sections = append(out.Sections, *cur)
			}
			cur = &Section{Heading: h, Lines: []string{}, Start: ln.Start, BodyStart: ln.End}
		} else if cur != nil {
			cur.Lines = append(cur.Lines, ln.Text)
		}
	}
	if cur != nil {
		cur.End = utf8.RuneCountInString(in.Text)
		out.Sections = append(out.Sections, *cur)
	}
	if inFence {
		out.Open, out.OpenLine, out.OpenOpener = true, openLine, openText
	}
	return out
}

type UnterminatedFenceIn struct{ Text string }
type UnterminatedFenceOut struct {
	Open   bool
	Line   int
	Opener string
}

func UnterminatedFence(in UnterminatedFenceIn) UnterminatedFenceOut {
	s := Scan(ScanIn{in.Text})
	return UnterminatedFenceOut{s.Open, s.OpenLine, s.OpenOpener}
}

type NumberedLine struct {
	Index int
	Line  string
}
type UnfencedIn struct {
	Lines    []string
	Document bool // the lines are a whole document: a leading frontmatter block is skipped before fences
}
type UnfencedOut struct{ Lines []NumberedLine }

// UnfencedNumbered keeps each line outside a code fence with its position.
func UnfencedNumbered(in UnfencedIn) UnfencedOut {
	head := -1
	if in.Document {
		if c := FrontmatterClose(FrontmatterCloseIn{in.Lines}); c.Found {
			head = c.Index
		}
	}
	var out []NumberedLine
	var fence fenceState
	inFence := false
	for i, ln := range in.Lines {
		if i <= head {
			out = append(out, NumberedLine{i, ln})
			continue
		}
		if !inFence {
			if f, ok := opened(ln); ok {
				fence, inFence = f, true
				continue
			}
			out = append(out, NumberedLine{i, ln})
		} else if closes(ln, fence) {
			inFence = false
		}
	}
	return UnfencedOut{out}
}

type UnfencedLinesOut struct{ Lines []string }

// UnfencedLines is UnfencedNumbered without positions or frontmatter.
func UnfencedLines(in UnfencedIn) UnfencedLinesOut {
	var out []string
	for _, n := range UnfencedNumbered(in).Lines {
		out = append(out, n.Line)
	}
	return UnfencedLinesOut{out}
}

type IndentedCodeIn struct{ Line string }
type IndentedCodeOut struct{ Indented bool }

// IndentedCode tests for four leading columns. A tab reaches the next tab stop.
func IndentedCode(in IndentedCodeIn) IndentedCodeOut {
	return IndentedCodeOut{strings.HasPrefix(in.Line, "    ") || strings.HasPrefix(strings.TrimLeft(in.Line, " "), "\t")}
}

type HTMLCommentIn struct {
	Line   string
	Active bool
}
type HTMLCommentOut struct {
	Visible string
	Active  bool
}

// WithoutHTMLComments returns the visible part of one line and the comment state for the next line.
func WithoutHTMLComments(in HTMLCommentIn) HTMLCommentOut {
	return withoutComments(in, false)
}

// WithoutMarkdownComments also respects inline code spans on this line.
// Callers walk fenced blocks separately, leaving their contents untouched.
func WithoutMarkdownComments(in HTMLCommentIn) HTMLCommentOut {
	return withoutComments(in, true)
}

func withoutComments(in HTMLCommentIn, markdown bool) HTMLCommentOut {
	line, active := in.Line, in.Active
	if !active && !strings.Contains(line, "<!--") {
		return HTMLCommentOut{line, false}
	}

	// The last run of each width tells us if an opener has a mate,
	// without rescanning the rest of the line for each unmatched run.
	width := func(s string) int { return len(s) - len(strings.TrimLeft(s, "`")) }
	last := map[int]int{}
	if markdown {
		for i := 0; i < len(line); {
			if line[i] != '`' {
				i++
				continue
			}
			n := width(line[i:])
			last[n] = i
			i += n
		}
	}
	var visible strings.Builder
	start, span := 0, 0
	for i := 0; i < len(line); {
		switch {
		case active:
			end := strings.Index(line[i:], "-->")
			if end < 0 {
				return HTMLCommentOut{visible.String(), true}
			}
			i += end + 3
			start, active = i, false
		case markdown && line[i] == '`':
			n := width(line[i:])
			if span == n {
				span = 0
			} else if span == 0 && last[n] > i {
				span = n
			}
			i += n
		case span != 0:
			i++
		case markdown && line[i] == '\\' && i+1 < len(line):
			i += 2
		case strings.HasPrefix(line[i:], "<!--"):
			visible.WriteString(line[start:i])
			i += 4
			active = true
		default:
			i++
		}
	}
	if !active {
		visible.WriteString(line[start:])
	}
	return HTMLCommentOut{visible.String(), active}
}

type SectionsOfIn struct{ Text string }
type SectionsOfOut struct{ Sections []Section } // ordered: first key position, last value

func SectionsOf(in SectionsOfIn) SectionsOfOut {
	var out []Section
	pos := map[string]int{}
	for _, s := range Scan(ScanIn{in.Text}).Sections {
		if i, ok := pos[s.Heading]; ok {
			out[i] = s
			continue
		}
		pos[s.Heading] = len(out)
		out = append(out, s)
	}
	return SectionsOfOut{out}
}

type HeaderLinesIn struct{ Text string }
type HeaderLinesOut struct{ Lines []string }

// HeaderLines: unfenced lines before the first unfenced `## ` heading.
func HeaderLines(in HeaderLinesIn) HeaderLinesOut {
	secs := Scan(ScanIn{in.Text}).Sections
	var head []string
	for _, l := range splitLines(in.Text) {
		if len(secs) > 0 && l.Start >= secs[0].Start {
			break
		}
		head = append(head, l.Text)
	}
	return HeaderLinesOut{UnfencedLines(UnfencedIn{Lines: head}).Lines}
}

type SectionSpanIn struct{ Text, Heading string }
type SectionSpanOut struct {
	Found                 bool
	Start, BodyStart, End int
}

// SectionSpan: offsets of the LAST section named Heading.
func SectionSpan(in SectionSpanIn) SectionSpanOut {
	var out SectionSpanOut
	for _, s := range Scan(ScanIn{in.Text}).Sections {
		if s.Heading == in.Heading {
			out = SectionSpanOut{true, s.Start, s.BodyStart, s.End}
		}
	}
	return out
}

type RepeatedHeadingsIn struct{ Text string }
type RepeatedHeadingsOut struct{ Headings []string }

// RepeatedHeadings: headings seen more than once, in the order of their second occurrence.
func RepeatedHeadings(in RepeatedHeadingsIn) RepeatedHeadingsOut {
	seen, dup := map[string]bool{}, map[string]bool{}
	out := []string{}
	for _, s := range Scan(ScanIn{in.Text}).Sections {
		if seen[s.Heading] && !dup[s.Heading] {
			dup[s.Heading] = true
			out = append(out, s.Heading)
		}
		seen[s.Heading] = true
	}
	return RepeatedHeadingsOut{out}
}

// ---- header_val ----

type HeaderValIn struct{ Text, Name string }
type HeaderValOut struct {
	Found bool
	Value string
}

// headerRe is the pattern of one header name.
func headerRe(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^\*\*` + regexp.QuoteMeta(name) + `:\*\*[` + textx.SpaceClass + `]*(.+)$`)
}

// headerRes holds the patterns of the header names the checks read, built once at start and only read; a name not
// listed here is compiled on its call.
var headerRes = func() map[string]*regexp.Regexp {
	res := map[string]*regexp.Regexp{}
	for _, n := range []string{"Depends-on", "Covers", "Produces", "Consumes", "Awaiting-decision", "Blocked-on", "Governs", "Cross-references", "Invalidates", "Enforced-by", "Spec", "Served-path change"} {
		res[n] = headerRe(n)
	}
	return res
}()

// HeaderVal reads `**NAME:** value` (first match, re.M), stripped.
func HeaderVal(in HeaderValIn) HeaderValOut {
	re := headerRes[in.Name]
	if re == nil {
		re = headerRe(in.Name)
	}
	m := re.FindStringSubmatch(in.Text)
	if m == nil {
		return HeaderValOut{}
	}
	return HeaderValOut{true, pyStrip(m[1])}
}

// ---- acceptance ----

type AcceptanceFenceIn struct {
	Lines []string // the section's lines, or
	Text  string   // its text, split into lines when Lines is nil
}
type AcceptanceFenceOut struct {
	Found bool
	Body  string
}

func sectionLines(lines []string, text string) []string {
	if lines != nil {
		return lines
	}
	return lineTexts(splitLines(text))
}

// AcceptanceFence: body of the first backtick fence labelled bash, sh or shell; other fences are walked over.
func AcceptanceFence(in AcceptanceFenceIn) AcceptanceFenceOut {
	var fence fenceState
	inFence, runnable := false, false
	var body []string
	for _, ln := range sectionLines(in.Lines, in.Text) {
		if !inFence {
			f, ok := opened(ln)
			if !ok {
				continue
			}
			fence, inFence = f, true
			if f.marker == '`' {
				m, _ := matchFence(ln)
				switch trimBlankRight(m.rest) {
				case "bash", "sh", "shell":
					runnable, body = true, []string{}
				}
			}
		} else if closes(ln, fence) {
			if runnable {
				return AcceptanceFenceOut{true, strings.Join(body, "\n")}
			}
			inFence = false
		} else if runnable {
			body = append(body, ln)
		}
	}
	return AcceptanceFenceOut{}
}

type FirstFenceLineIn struct {
	Lines []string
	Text  string
}
type FirstFenceLineOut struct {
	Found bool
	Line  string
}

// FirstFenceLine: the first line that matches the fence grammar (opener or not), trimmed of blanks.
func FirstFenceLine(in FirstFenceLineIn) FirstFenceLineOut {
	for _, ln := range sectionLines(in.Lines, in.Text) {
		if _, ok := matchFence(ln); ok {
			return FirstFenceLineOut{true, strings.Trim(ln, " \t")}
		}
	}
	return FirstFenceLineOut{}
}

type NormalizeAcceptanceIn struct{ Raw string }
type NormalizeAcceptanceOut struct{ Text string }

// NormalizeAcceptance: CR and CRLF become LF; only the blank edge lines go.
func NormalizeAcceptance(in NormalizeAcceptanceIn) NormalizeAcceptanceOut {
	raw := strings.ReplaceAll(strings.ReplaceAll(in.Raw, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(raw, "\n")
	start, end := 0, len(lines)
	for start < end && pyStrip(lines[start]) == "" {
		start++
	}
	for end > start && pyStrip(lines[end-1]) == "" {
		end--
	}
	return NormalizeAcceptanceOut{strings.Join(lines[start:end], "\n")}
}

type AcceptanceDigestIn struct{ Command string }
type AcceptanceDigestOut struct{ Hex string }

func AcceptanceDigest(in AcceptanceDigestIn) AcceptanceDigestOut {
	h := sha256.Sum256([]byte(in.Command))
	return AcceptanceDigestOut{hex.EncodeToString(h[:])}
}
