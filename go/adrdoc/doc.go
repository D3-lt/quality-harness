// Package adrdoc is the one model of an ADR record, a task file and a tasks README as the corpus writes them
// today: a `# ` title, a head block (the `**Name:** value` headers and any prose before the first section), and
// `## ` sections. Parse keeps every prose line byte for byte; Emit writes the canonical layout, so a file is
// canonical exactly when Emit(Parse(text)) == text. Only the layout between the parts is canonical: one blank
// line after the title, after the head and between sections, one blank after a heading, no blank lines at the
// edge of a body, one final newline. A tool-written log section (Verification Log, Mutation Log) is adr-verify's:
// whether its entries sit directly under the heading or after one blank line is kept as found, since adr-verify
// writes both (appending to a section with a blank line after its heading keeps that line).
package adrdoc

import (
	"errors"
	"fmt"
	"strings"

	"adrlint/grammar"
)

// Section is one `## ` section: the heading text and its body lines, with no blank line at either edge.
type Section struct {
	Heading string
	Gap     bool // a log section only: one blank line between the heading and the first entry
	Body    []string
}

// Doc is a parsed file.
type Doc struct {
	Title    string   // the text after "# "
	Head     []string // the lines between the title and the first section, no blank line at either edge
	Sections []Section
}

// LogSections are written only by adr-verify (CLAUDE.md §4); their layout under the heading is kept (Gap).
var LogSections = map[string]bool{"Verification Log": true, "Mutation Log": true}

// ErrShape is a file this model cannot carry without losing bytes; such a file is never rewritten.
var ErrShape = errors.New("adrdoc: unsupported shape")

type ParseIn struct{ Text string }
type ParseOut struct{ Doc Doc }

// Parse reads a file. Headings inside a code fence are body text, as grammar.Scan reads them.
func Parse(in ParseIn) (ParseOut, error) {
	text := in.Text
	if strings.ContainsAny(text, "\r") {
		return ParseOut{}, fmt.Errorf("%w: a carriage return", ErrShape)
	}
	if strings.HasPrefix(text, "\xef\xbb\xbf") {
		return ParseOut{}, fmt.Errorf("%w: a byte order mark", ErrShape)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "# ") {
		return ParseOut{}, fmt.Errorf("%w: line 1 is not a `# ` title", ErrShape)
	}
	var d Doc
	d.Title = lines[0][2:]
	var cur *Section
	var head []string
	var fence grammar.FenceOpenedOut
	inFence := false
	for _, ln := range lines[1:] {
		if !inFence {
			if f := grammar.FenceOpened(grammar.FenceOpenedIn{Line: ln}); f.Opened {
				fence, inFence = f, true
			} else if h := grammar.Heading(grammar.HeadingIn{Line: ln}); h.OK {
				if cur != nil {
					d.Sections = append(d.Sections, *cur)
				}
				cur = &Section{Heading: h.Text}
				continue
			}
		} else if grammar.FenceCloses(grammar.FenceClosesIn{Line: ln, Marker: fence.Marker, Length: fence.Length}).Closes {
			inFence = false
		}
		if cur == nil {
			head = append(head, ln)
		} else {
			cur.Body = append(cur.Body, ln)
		}
	}
	if cur != nil {
		d.Sections = append(d.Sections, *cur)
	}
	d.Head = trimBlank(head)
	for i := range d.Sections {
		s := &d.Sections[i]
		s.Gap = LogSections[s.Heading] && len(s.Body) > 1 && s.Body[0] == "" && s.Body[1] != ""
		s.Body = trimBlank(s.Body)
	}
	return ParseOut{Doc: d}, nil
}

func trimBlank(ls []string) []string {
	s, e := 0, len(ls)
	for s < e && ls[s] == "" {
		s++
	}
	for e > s && ls[e-1] == "" {
		e--
	}
	return append([]string{}, ls[s:e]...)
}

type EmitIn struct{ Doc Doc }
type EmitOut struct{ Text string }

// Emit writes the canonical layout.
func Emit(in EmitIn) EmitOut {
	d := in.Doc
	var blocks []string
	blocks = append(blocks, "# "+d.Title)
	if len(d.Head) > 0 {
		blocks = append(blocks, strings.Join(d.Head, "\n"))
	}
	for _, s := range d.Sections {
		b := "## " + s.Heading
		switch {
		case len(s.Body) == 0:
		case LogSections[s.Heading] && s.Gap:
			b += "\n\n" + strings.Join(s.Body, "\n")
		case LogSections[s.Heading]:
			b += "\n" + strings.Join(s.Body, "\n")
		default:
			b += "\n\n" + strings.Join(s.Body, "\n")
		}
		blocks = append(blocks, b)
	}
	return EmitOut{Text: strings.Join(blocks, "\n\n") + "\n"}
}

type CanonicalIn struct{ Text string }
type CanonicalOut struct {
	Canonical bool
	Text      string // the canonical form ("" when the shape is unsupported)
	Err       error  // the shape Parse refused
}

// Canonical says whether a file is in canonical form, and what that form is.
func Canonical(in CanonicalIn) CanonicalOut {
	p, err := Parse(ParseIn{Text: in.Text})
	if err != nil {
		return CanonicalOut{Err: err}
	}
	t := Emit(EmitIn{Doc: p.Doc}).Text
	return CanonicalOut{Canonical: t == in.Text, Text: t}
}

// ---- headers ----

// header is the line form `**Name:** value`.
func headerPrefix(name string) string { return "**" + name + ":**" }

type HeaderIn struct {
	Doc  Doc
	Name string
}
type HeaderOut struct {
	Value string
	Found bool
}

// Header reads the first `**Name:** value` line of the head, as grammar.HeaderVal reads it.
func Header(in HeaderIn) HeaderOut {
	v := grammar.HeaderVal(grammar.HeaderValIn{Text: strings.Join(in.Doc.Head, "\n"), Name: in.Name})
	return HeaderOut{Value: v.Value, Found: v.Found}
}

type SetHeaderIn struct {
	Doc   Doc
	Name  string
	Value string
	After string // when the header is absent: insert it after this header's line ("" = after the last header line)
}
type SetHeaderOut struct{ Doc Doc }

// SetHeader replaces the value on the first line of the header, or inserts the line. The value is one line.
func SetHeader(in SetHeaderIn) (SetHeaderOut, error) {
	if strings.ContainsAny(in.Value, "\n\r") {
		return SetHeaderOut{}, fmt.Errorf("adrdoc: a header value is one line: %q", in.Value)
	}
	d := clone(in.Doc)
	line := headerPrefix(in.Name) + " " + in.Value
	for i, l := range d.Head {
		if strings.HasPrefix(l, headerPrefix(in.Name)) {
			d.Head[i] = line
			return SetHeaderOut{Doc: d}, nil
		}
	}
	at := -1
	for i, l := range d.Head {
		if in.After != "" && strings.HasPrefix(l, headerPrefix(in.After)) {
			at = i
			break
		}
		if in.After == "" && strings.HasPrefix(l, "**") && strings.Contains(l, ":**") {
			at = i
		}
	}
	if at < 0 {
		at = len(d.Head) - 1
	}
	d.Head = append(d.Head[:at+1], append([]string{line}, d.Head[at+1:]...)...)
	return SetHeaderOut{Doc: d}, nil
}

func clone(d Doc) Doc {
	out := Doc{Title: d.Title, Head: append([]string{}, d.Head...)}
	for _, s := range d.Sections {
		out.Sections = append(out.Sections, Section{Heading: s.Heading, Gap: s.Gap, Body: append([]string{}, s.Body...)})
	}
	return out
}

// ---- sections ----

type SectionIn struct {
	Doc     Doc
	Heading string
}
type SectionOut struct {
	Index int // -1 when absent
}

// Find names the LAST section with the heading, as grammar.SectionSpan does.
func Find(in SectionIn) SectionOut {
	at := -1
	for i, s := range in.Doc.Sections {
		if s.Heading == in.Heading {
			at = i
		}
	}
	return SectionOut{Index: at}
}

type SetBodyIn struct {
	Doc     Doc
	Heading string
	Text    string
}
type SetBodyOut struct{ Doc Doc }

// SetBody replaces one section's body with Text. A log section is refused: adr-verify alone writes it. Text that
// would open a section of its own (an unfenced `## ` line) or leave a fence open is refused, since either changes
// the structure around the section.
func SetBody(in SetBodyIn) (SetBodyOut, error) {
	if LogSections[in.Heading] {
		return SetBodyOut{}, fmt.Errorf("adrdoc: ## %s is tool-written by adr-verify and never set by hand (CLAUDE.md §4)", in.Heading)
	}
	at := Find(SectionIn{Doc: in.Doc, Heading: in.Heading}).Index
	if at < 0 {
		return SetBodyOut{}, fmt.Errorf("adrdoc: no `## %s` section", in.Heading)
	}
	if strings.ContainsAny(in.Text, "\r") {
		return SetBodyOut{}, fmt.Errorf("adrdoc: the text holds a carriage return")
	}
	body := trimBlank(strings.Split(strings.TrimSuffix(in.Text, "\n"), "\n"))
	probe, err := Parse(ParseIn{Text: "# probe\n\n## probe\n\n" + strings.Join(body, "\n") + "\n"})
	if err != nil {
		return SetBodyOut{}, err
	}
	if len(probe.Doc.Sections) != 1 {
		return SetBodyOut{}, fmt.Errorf("adrdoc: the text holds an unfenced `## ` line, which would start another section")
	}
	if grammar.UnterminatedFence(grammar.UnterminatedFenceIn{Text: strings.Join(body, "\n") + "\n"}).Open {
		return SetBodyOut{}, fmt.Errorf("adrdoc: the text leaves a code fence open")
	}
	d := clone(in.Doc)
	d.Sections[at].Body = body
	return SetBodyOut{Doc: d}, nil
}

// ---- tables ----

// Cell escapes a table cell: a pipe is the column separator in GFM, so it is written `\|`; a line break cannot
// sit in a cell.
func Cell(s string) (string, error) {
	if strings.ContainsAny(s, "\n\r") {
		return "", fmt.Errorf("adrdoc: a table cell is one line: %q", s)
	}
	return strings.ReplaceAll(s, "|", `\|`), nil
}

// Row is a GFM table row of already-escaped cells.
func Row(cells []string) string { return "| " + strings.Join(cells, " | ") + " |" }

type AppendRowIn struct {
	Doc     Doc
	Heading string // the section holding the table
	First   string // the table's first header cell, which names the table in its section
	Row     string
}
type AppendRowOut struct{ Doc Doc }

// AppendRow puts a row after the last row of the table whose header row starts with `| First |`.
func AppendRow(in AppendRowIn) (AppendRowOut, error) {
	at := Find(SectionIn{Doc: in.Doc, Heading: in.Heading}).Index
	if at < 0 {
		return AppendRowOut{}, fmt.Errorf("adrdoc: no `## %s` section", in.Heading)
	}
	d := clone(in.Doc)
	body := d.Sections[at].Body
	start := -1
	for i, l := range body {
		if strings.HasPrefix(l, "| "+in.First+" |") {
			start = i
			break
		}
	}
	if start < 0 || start+1 >= len(body) || !strings.HasPrefix(body[start+1], "|-") && !strings.HasPrefix(body[start+1], "| -") && !strings.HasPrefix(body[start+1], "|:") {
		return AppendRowOut{}, fmt.Errorf("adrdoc: no `| %s |` table in ## %s", in.First, in.Heading)
	}
	end := start + 2
	for end < len(body) && strings.HasPrefix(body[end], "|") {
		end++
	}
	body = append(body[:end], append([]string{in.Row}, body[end:]...)...)
	d.Sections[at].Body = body
	return AppendRowOut{Doc: d}, nil
}
