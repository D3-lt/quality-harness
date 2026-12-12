// Package adr is check_adr (plugin/bin/adr-lint 1145): the checks of one ADR record that are about the record
// itself: its Status, Alternatives Considered, Wiring & Contract Changes, Out of Scope dispositions and Spec header.
//
// The check reads text it is given; the files it needs besides (the catalog README beside the record, the Spec
// file candidates) are asked of an Env, the shared git listing of a Corpus, so a test hands it a fake world.
// Findings go to one collector, in Python's order. The caller read the record as read_named does: UTF-8 with
// replacement, CRLF and CR as LF.
package adr

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"adrlint/checks"
	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/report"
	"adrlint/textx"
)

// In is what Check needs. World.Root "" is Python's root None (no git); Corpus may then be nil.
type In struct {
	Name   string // Path(adr_path).name
	Path   string // adr_path as given
	Dir    string // its parent as given
	Text   string
	World  checksio.World
	Env    corpus.Env
	Errors *report.Findings
}

// Out is the Spec file check_adr returns; Found false is None (no spec to read).
type Out struct {
	Spec  string
	Found bool
}

var (
	catalogRow  = regexp.MustCompile(`(?m)^\|[` + sp + `]*\[ADR-[` + textx.DigitClass + `]+[^\]]*\]\([^)]+\)`)
	markdownURL = regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)
	urlScheme   = regexp.MustCompile(`(?i)^[a-z]+://`)
	nearStatus  = regexp.MustCompile(`(?m)^[ \t]*\*{0,2}[Ss][Tt][Aa][Tt][Uu][Ss]\*{0,2}`)
	placeholder = regexp.MustCompile(`^<.*>$`)
	driveStart  = regexp.MustCompile(`^[A-Za-z]:`)
)

// universal is the newline reading of Path.read_text: CRLF and lone CR become LF.
func universal(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func join(dir, name string) string {
	switch {
	case strings.HasPrefix(name, "/"):
		return name
	case dir == "":
		return name
	}
	return strings.TrimRight(dir, "/") + "/" + name
}

// pathOf is str(Path(s)): empty and `.` components dropped, `..` kept.
func pathOf(s string) string {
	var keep []string
	for _, p := range strings.Split(s, "/") {
		if p != "" && p != "." {
			keep = append(keep, p)
		}
	}
	out := strings.Join(keep, "/")
	if strings.HasPrefix(s, "/") {
		return "/" + out
	}
	if out == "" {
		return "."
	}
	return out
}

// looksAbsolute is looks_absolute (adr-lint 217): a drive prefix or a leading separator in either spelling.
func looksAbsolute(p string) bool {
	return driveStart.MatchString(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\")
}

func (in In) exists(p string) bool {
	_, err := in.Env.Stat(corpus.StatIn{Path: p})
	return err == nil
}

func addAll(errs *report.Findings, f checks.Findings) {
	for _, b := range f.Blocking {
		errs.Append(b)
	}
	for _, a := range f.Advice {
		errs.Advise(a)
	}
}

func kindOf(value string) string { return rows.StatusKind(rows.WordIn{Value: value}).Kind }

// Check is check_adr.
func Check(in In) Out {
	errs, text, name := in.Errors, in.Text, in.Name
	if strings.ContainsRune(text, 0) {
		errs.Append(name + ": holds NUL bytes, so it is not UTF-8 text (saved as UTF-16, or binary?) and no gate can read it. Save it as UTF-8.")
		return Out{}
	}
	if n := Numbers(NumbersIn{Name: name, Text: text}); n.HaveName && n.HaveTitle && n.NameN != n.TitleN {
		errs.Append(fmt.Sprintf("%s: filename names ADR-%d and the title names ADR-%d; one record cannot be both", name, n.NameN, n.TitleN))
	}
	root := in.World.Root
	world := in.World
	if world.Corpus == nil {
		// No git: the corpus answers "could not look" and never lists a tree.
		world.Corpus = corpus.New(corpus.NewIn{Env: corpus.NewFake(corpus.NewFakeIn{})})
	}

	st := rows.RecordStatus(rows.StatusIn{Text: text})
	if st.Found && st.Source == "inline" {
		if sec := rows.StatusSection(rows.StatusIn{Text: text}); sec.Found && kindOf(sec.Value) != kindOf(st.Value) {
			errs.Advise(fmt.Sprintf("%s: its **Status:** line says `%s` and its ## Status section says `%s`; every reader reads the line, so the section is ignored. Make them agree, or remove one", name, st.Value, sec.Value))
		}
	}
	labels := rows.StatusLabels(rows.StatusIn{Text: text}).Labels
	kinds := map[string]bool{}
	for _, v := range labels {
		kinds[kindOf(v)] = true
	}
	if len(kinds) > 1 {
		var shown []string
		for _, v := range labels {
			shown = append(shown, "`"+clipped(v, 40)+"`")
		}
		errs.Advise(fmt.Sprintf("%s: it has %d **Status:** lines that disagree (%s); every reader reads the first, `%s`. Keep one", name, len(labels), strings.Join(shown, ", "), clipped(labels[0], 40)))
	}
	in.catalogAdvice(st)

	switch {
	case !st.Found:
		msg := name + ": no **Status:** line or `## Status` section (a `### Status` heading, or one inside a code fence, is not read)"
		for _, loc := range nearStatus.FindAllStringIndex(text, -1) {
			r, _ := utf8.DecodeRuneInString(text[loc[1]:])
			if loc[1] < len(text) && !textx.IsWord(r) && !textx.IsSpace(r) && r != ':' && r != '*' {
				msg += fmt.Sprintf("; a line starts like one, but its `%c` (U+%04X) is not the colon `:`", r, r)
				break
			}
		}
		errs.Unprove(msg)
	case strings.Trim(st.Value, ": \t") == "":
		where := "**Status:** line is"
		if st.Source == "section" {
			where = "## Status section is"
		}
		errs.Unprove(fmt.Sprintf("%s: the %s empty, so no reader can tell whether this decision was taken", name, where))
	case !rows.StatusKind(rows.WordIn{Value: st.Value}).Found:
		msg := fmt.Sprintf("%s: Status `%s` starts with no status adr-lint recognises (Accepted, Active, Proposed, Draft, Rejected, Superseded, Withdrawn or Deprecated); adr-next calls a record undecided, a plan and not a work order, unless its Status starts with the word Accepted or Active", name, st.Value)
		first, _ := utf8.DecodeRuneInString(st.Value)
		if !unicode.IsLetter(first) && !unicode.IsNumber(first) {
			msg += fmt.Sprintf("; it starts with `%c` (U+%04X), which is not a letter", first, first)
		}
		if strings.ContainsRune(st.Value, 0xFFFD) {
			msg += "; the value holds U+FFFD, which is what bytes that are not UTF-8 are read as"
		}
		errs.Advise(msg)
	}

	secs := grammar.SectionsOf(grammar.SectionsOfIn{Text: text}).Sections
	last := func(h string) ([]string, bool) {
		for _, s := range secs {
			if s.Heading == h {
				return s.Lines, true
			}
		}
		return nil, false
	}
	addAll(errs, checks.CheckRepeatedHeadings(checks.RepeatedHeadingsIn{Name: name, Text: text}))
	addAll(errs, checks.CheckUnterminatedFence(checks.FenceIn{Name: name, Text: text}))
	addAll(errs, checks.CheckConflictMarkers(checks.FenceIn{Name: name, Text: text}))

	altLines, hasAlts := last("Alternatives Considered")
	alts := 0
	for _, l := range altLines {
		if strings.HasPrefix(pyStrip(l), "-") {
			alts++
		}
	}
	if alts == 0 {
		absent := ""
		if !hasAlts {
			absent = ": the record has no `## Alternatives Considered` section"
			var near strings.Builder
			for _, s := range secs {
				if strings.Contains(pyLower(s.Heading), "alternative") {
					near.WriteString("; it has `## " + s.Heading + "`")
				}
			}
			absent += textx.Slice(near.String(), 0, 200)
		}
		errs.Append(name + ": Alternatives Considered has no entries" + absent)
	}
	wiringLines, _ := last("Wiring & Contract Changes")
	wiring := false
	for _, l := range wiringLines {
		wiring = wiring || pyStrip(l) != ""
	}
	if !wiring {
		errs.Append(name + ": Wiring & Contract Changes empty (write 'None — implementation-internal only' if true)")
	}
	scopeLines, _ := last("Out of Scope")
	for _, s := range ScopeBullets(scopeLines) {
		d, ok := DispositionSpan(s)
		if ok && ClosesTheLine(s, d.End) && startsPermanent(d.Inner) {
			perm := checks.CheckPermanentDisposition(checks.PermanentIn{Inner: d.Inner, Record: name})
			addAll(errs, perm.Findings)
			for _, c := range perm.FileCitations {
				checksio.CheckPermanentFileCitation(checksio.FileCitationIn{World: world, Receipt: c.Receipt, Record: c.Record, Entry: c.Entry, Errors: errs})
			}
		} else if !carriesADisposition(s) {
			errs.Advise(name + ": Out of Scope entry ends with no machine-readable disposition — a reason in prose is not one, and `adr-debt` cannot sweep it. End the entry with '(permanent: boundary: <reason>)', '(external: <where>: <pointer>)' for a target another repository owns, '(permanent: fact: <claim>; citation: <typed receipt>)', or '(deferred: <pointer>)': " + clipped(s, 70))
		}
	}

	spec := grammar.HeaderVal(grammar.HeaderValIn{Text: text, Name: "Spec"})
	if !spec.Found {
		errs.Advise(name + ": no **Spec:** header (use 'None — no spec stage')")
	}
	served := grammar.HeaderVal(grammar.HeaderValIn{Text: text, Name: "Served-path change"})
	if !served.Found || served.Value == "" {
		errs.Advise(name + ": no **Served-path change:** header — say in one sentence what a user or agent experiences differently once this ships, or write 'None — this ADR changes only measurement or tooling'. An ADR that improves the measurement reads identically to one that improves the thing.")
	} else if placeholder.MatchString(pyStrip(served.Value)) {
		errs.Append(name + ": **Served-path change:** is still the template placeholder")
		return Out{}
	}
	if !spec.Found {
		return Out{}
	}
	value := strings.Trim(spec.Value, "`<> ")
	if strings.HasPrefix(pyLower(value), "none") {
		return Out{}
	}
	file := pathOf(value)
	if !looksAbsolute(value) {
		candidates := []string{join(in.Dir, file)}
		if root != "" {
			candidates = append(candidates, join(root, file))
		}
		for _, c := range candidates {
			if in.exists(c) {
				return Out{Spec: c, Found: true}
			}
		}
		errs.Append(fmt.Sprintf("%s: Spec: names '%s' but the file does not exist (tried ADR-relative and repo-root-relative)", name, value))
		return Out{}
	}
	if !in.exists(file) {
		errs.Append(fmt.Sprintf("%s: Spec: names '%s' but the file does not exist", name, value))
		return Out{}
	}
	return Out{Spec: file, Found: true}
}

// catalogAdvice is the catalog arm: a governing record the README beside it does not link.
func (in In) catalogAdvice(st rows.StatusOut) {
	catalog := join(in.Dir, "README.md")
	if !st.Found || kindOf(st.Value) != "governing" {
		return
	}
	if s, err := in.Env.Stat(corpus.StatIn{Path: catalog}); err != nil || !s.IsRegular {
		return
	}
	data, err := in.Env.ReadFile(corpus.ReadFileIn{Path: catalog})
	if err != nil {
		return
	}
	listing := universal(corpus.DecodeReplace(data.Data))
	if !catalogRow.MatchString(listing) {
		return
	}
	own, err := in.Env.Resolve(corpus.ResolveIn{Path: in.Path})
	if err != nil {
		return
	}
	for _, m := range markdownURL.FindAllStringSubmatch(listing, -1) {
		local := pyStrip(strings.SplitN(m[1], "#", 2)[0])
		if local == "" || urlScheme.MatchString(local) || strings.ContainsRune(local, 0) {
			continue
		}
		got, err := in.Env.Resolve(corpus.ResolveIn{Path: join(in.Dir, local)})
		if err == nil && got.Path == own.Path {
			return
		}
	}
	in.Errors.Advise(fmt.Sprintf("%s: it is %s and the catalog beside it, README.md, does not link it; add its row in the same commit (adr-retire-check refuses a governing record the catalog does not link)", in.Name, clipped(st.Value, 40)))
}
