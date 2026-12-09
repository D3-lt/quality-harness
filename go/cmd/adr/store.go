package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"adrlint/adrdoc"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/ixfile"
)

// The corpus structure in the adr index (docs/port/adr-crud.md). One graph per worktree, named <w:ID> (ID: the
// sha256 of the worktree's top), so worktrees of one clone share the file and never each other's nodes:
//
//	<w:ID> <qh:top> "/repo" <w:ID> .
//	<a:ADR-007> <qh:kind> "record" <w:ID> .        record | task | readme
//	<a:ADR-007> <qh:path> "docs/adr/ADR-007-x.md" <w:ID> .
//	<a:ADR-007> <qh:sha> "<sha256 of the bytes adr last wrote or admitted>" <w:ID> .
//	<a:ADR-007> <qh:title> "..." / <qh:status> "..." <w:ID> .
//	<a:ADR-007/T2> <qh:task_of> <a:ADR-007> <w:ID> .
//	<a:ADR-007/T2> <qh:depends_on> <a:ADR-007/T1> <w:ID> .
//	<a:ADR-007/T2> <qh:tests> "tests/x.test.mjs::the name" <w:ID> .
//
// Every other line of the file (adr-lint's verdicts, other worktrees' graphs) is carried through as read.

type stmt struct {
	s, p, o string
	iri     bool // o is an IRI (<a:...>), else a literal's value
}

func lit(s, p, o string) stmt { return stmt{s: s, p: p, o: o} }
func ref(s, p, o string) stmt { return stmt{s: s, p: p, o: o, iri: true} }

type store struct {
	others []string          // lines of the file this worktree's graph does not own, in order
	mine   map[string][]stmt // by subject
}

// locked runs f under the index's lock, over the index as it is once the lock is held.
func (a *app) locked(f func(*store) (string, error)) (string, error) {
	if err := a.env.MkdirAll(corpus.MkdirAllIn{Path: filepath.Dir(a.index)}); err != nil {
		return "", err
	}
	unlock, err := ixfile.Lock(a.index + ".lock")
	if err != nil {
		return "", fmt.Errorf("the index lock: %w", err)
	}
	defer unlock()
	st, err := a.load()
	if err != nil {
		return "", err
	}
	return f(st)
}

// load reads the index; a missing, cut or other-format file is an empty one (the next save rebuilds it).
func (a *app) load() (*store, error) {
	st := &store{mine: map[string][]stmt{}}
	raw, err := a.env.ReadFile(corpus.ReadFileIn{Path: a.index})
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	body, err := ixfile.Open(raw.Data)
	if err != nil {
		return st, nil
	}
	_, body, _ = strings.Cut(body, "\n")
	for body != "" {
		line, rest, _ := strings.Cut(body, "\n")
		body = rest
		s, p, o, g, err := ixfile.ParseQuad(line)
		if err != nil {
			return &store{mine: map[string][]stmt{}}, nil
		}
		if ixfile.Structural(s) && g == a.wtNode {
			if strings.HasPrefix(s, "<a:") {
				// the object is an IRI when the line has one there: the text after S and P starts with "<"
				st.mine[s] = append(st.mine[s], stmt{s: s, p: p, o: o, iri: strings.HasPrefix(line[len(s)+1+len(p)+1:], "<")})
			}
			continue
		}
		st.others = append(st.others, line)
	}
	return st, nil
}

// save writes the index: the others' lines as read, then this worktree's graph, sorted; temp file, rename.
func (a *app) save(st *store) error {
	var b strings.Builder
	b.WriteString(ixfile.FormatLine())
	for _, l := range st.others {
		b.WriteString(l + "\n")
	}
	g := a.wtNode
	fmt.Fprintf(&b, "%s <qh:top> %s %s .\n", g, ixfile.Lit(a.top), g)
	subs := make([]string, 0, len(st.mine))
	for s := range st.mine {
		subs = append(subs, s)
	}
	sort.Strings(subs)
	for _, s := range subs {
		for _, x := range st.mine[s] {
			o := x.o
			if !x.iri {
				o = ixfile.Lit(o)
			}
			fmt.Fprintf(&b, "%s %s %s %s .\n", x.s, x.p, o, g)
		}
	}
	return a.env.AtomicWrite(corpus.AtomicWriteIn{Path: a.index, Data: ixfile.Seal(b.String())})
}

func (st *store) get(subject, pred string) (string, bool) {
	for _, x := range st.mine[subject] {
		if x.p == pred {
			return x.o, true
		}
	}
	return "", false
}

// shaOf is what the index recorded for a corpus file, by its repository-relative path.
func (st *store) shaOf(rel string) (string, bool) {
	for s, xs := range st.mine {
		for _, x := range xs {
			if x.p == "<qh:path>" && x.o == rel {
				return st.get(s, "<qh:sha>")
			}
		}
	}
	return "", false
}

// guard refuses to overwrite a file changed by hand: one whose bytes are not what adr last wrote or admitted, or,
// for a file the index has never seen, one not in canonical form.
func (a *app) guard(st *store, rel, text string) error {
	if sha, ok := st.shaOf(rel); ok {
		if sha != ixfile.Sum256(text) {
			return refuse("%s was changed by hand since adr last wrote it (the index holds sha %s, the file is %s): run `adr normalize %s` to read it back, then run this command again",
				rel, sha[:12], ixfile.Sum256(text)[:12], rel)
		}
		return nil
	}
	if c := adrdoc.Canonical(adrdoc.CanonicalIn{Text: text}); !c.Canonical {
		return refuse("%s is not in canonical form and the index has not seen it: run `adr normalize %s` first", rel, rel)
	}
	return nil
}

// write is one file a command produces.
type write struct {
	path   string // absolute
	old    string
	exists bool
	text   string
}

// commit guards every file the command overwrites, then writes them all and the index; --dry-run prints the diffs.
// The files are written one by one (temp file, rename), the index last: a crash between two leaves the later
// files as they were, and a file written but not indexed reads as changed by hand until normalized.
func (a *app) commit(st *store, ws []write, summary string) (string, error) {
	for _, w := range ws {
		if w.exists {
			if err := a.guard(st, a.relOf(w.path), w.old); err != nil {
				return "", err
			}
		}
		if c := adrdoc.Canonical(adrdoc.CanonicalIn{Text: w.text}); !c.Canonical {
			return "", fmt.Errorf("internal: %s would not be canonical (%v)", a.relOf(w.path), c.Err)
		}
	}
	var out strings.Builder
	if a.opts.dry {
		for _, w := range ws {
			out.WriteString(diff(diffIn{Path: a.relOf(w.path), Old: w.old, New: w.text, Exists: w.exists}))
		}
		out.WriteString("dry run: nothing written\n")
		return out.String(), nil
	}
	written := map[string]bool{}
	for _, w := range ws {
		if err := a.env.MkdirAll(corpus.MkdirAllIn{Path: filepath.Dir(w.path)}); err != nil {
			return "", err
		}
		if err := a.env.AtomicWrite(corpus.AtomicWriteIn{Path: w.path, Data: []byte(w.text)}); err != nil {
			return "", err
		}
		written[a.relOf(w.path)] = true
		fmt.Fprintf(&out, "wrote %s\n", a.relOf(w.path))
	}
	if err := a.refresh(st, written); err != nil {
		return out.String(), err
	}
	if err := a.save(st); err != nil {
		return out.String(), err
	}
	out.WriteString(summary)
	return out.String(), nil
}

// refresh rebuilds this worktree's graph from the corpus. A file's node is rebuilt when the file is trusted: just
// written, unchanged since the index recorded it, or new to the index and canonical. A file changed by hand keeps
// the node the index already held (its old sha among it), so the change stays visible until it is normalized.
func (a *app) refresh(st *store, written map[string]bool) error {
	recs, err := a.scan()
	if err != nil {
		return err
	}
	next := map[string][]stmt{}
	keep := func(subject string) {
		if old, ok := st.mine[subject]; ok {
			next[subject] = old
		}
	}
	trusted := func(rel, text string) bool {
		if written[rel] {
			return true
		}
		if sha, ok := st.shaOf(rel); ok {
			return sha == ixfile.Sum256(text)
		}
		return adrdoc.Canonical(adrdoc.CanonicalIn{Text: text}).Canonical
	}
	for _, r := range recs {
		rn := node{rec: r}
		cellOf := map[string]string{}
		if r.readme != "" {
			text, err := a.read(r.readme)
			if err != nil {
				return err
			}
			sub := "<a:" + r.id + "/README>"
			if trusted(a.relOf(r.readme), text) {
				next[sub] = []stmt{lit(sub, "<qh:kind>", "readme"), lit(sub, "<qh:path>", a.relOf(r.readme)), lit(sub, "<qh:sha>", ixfile.Sum256(text)),
					ref(sub, "<qh:readme_of>", rn.subject())}
			} else {
				keep(sub)
			}
			if d, err := adrdoc.Parse(adrdoc.ParseIn{Text: text}); err == nil {
				for t, row := range indexRows(d.Doc) {
					if c := cells(row); len(c) > 2 {
						cellOf[t] = strings.TrimSpace(c[2])
					}
				}
			}
		}
		text, err := a.read(r.path)
		if err != nil {
			return err
		}
		if trusted(a.relOf(r.path), text) {
			s := rn.subject()
			title := ""
			if d, err := adrdoc.Parse(adrdoc.ParseIn{Text: text}); err == nil {
				_, title, _ = strings.Cut(d.Doc.Title, ": ")
			}
			next[s] = []stmt{lit(s, "<qh:kind>", "record"), lit(s, "<qh:path>", a.relOf(r.path)), lit(s, "<qh:sha>", ixfile.Sum256(text)),
				lit(s, "<qh:title>", title), lit(s, "<qh:status>", rows.RecordStatus(rows.StatusIn{Text: text}).Value)}
		} else {
			keep(rn.subject())
		}
		for i := range r.tasks {
			t := r.tasks[i]
			tn := node{rec: r, task: &t}
			s := tn.subject()
			text, err := a.read(t.path)
			if err != nil {
				return err
			}
			if !trusted(a.relOf(t.path), text) {
				keep(s)
				continue
			}
			p, err := adrdoc.Parse(adrdoc.ParseIn{Text: text})
			if err != nil {
				keep(s)
				continue
			}
			_, title, _ := strings.Cut(p.Doc.Title, ": ")
			status := cellOf[t.id]
			if h := adrdoc.Header(adrdoc.HeaderIn{Doc: p.Doc, Name: "Status"}); h.Found {
				status = h.Value
			}
			xs := []stmt{lit(s, "<qh:kind>", "task"), lit(s, "<qh:path>", a.relOf(t.path)), lit(s, "<qh:sha>", ixfile.Sum256(text)),
				lit(s, "<qh:title>", title), lit(s, "<qh:status>", status), ref(s, "<qh:task_of>", rn.subject())}
			for _, d := range dependsOn(r, p.Doc) {
				xs = append(xs, ref(s, "<qh:depends_on>", d))
			}
			for _, tr := range testRows(p.Doc) {
				xs = append(xs, lit(s, "<qh:tests>", tr))
			}
			next[s] = xs
		}
	}
	st.mine = next
	return nil
}

// dependsOn is a task's Depends-on as subjects: a bare Tk is a sibling, ADR-M-Tk or ADR-M/Tk a task of another record.
func dependsOn(r record, d adrdoc.Doc) []string {
	h := adrdoc.Header(adrdoc.HeaderIn{Doc: d, Name: "Depends-on"})
	if !h.Found {
		return nil
	}
	sp := grammar.SplitDependencies(grammar.SplitDependenciesIn{Value: h.Value})
	var out []string
	for _, l := range sp.Local {
		for _, t := range grammar.WordTIDs(grammar.WordTIDsIn{Text: strings.ToUpper(l)}).IDs {
			out = append(out, "<a:"+r.id+"/"+t+">")
		}
	}
	for _, q := range sp.Qualified {
		if m := nodeID.FindStringSubmatch(strings.ReplaceAll(q, " ", "-")); m != nil {
			out = append(out, fmt.Sprintf("<a:%s/T%s>", recordID(m[1]), strings.TrimLeft(m[2], "0")))
		}
	}
	return out
}

// recordID is the id the corpus's file names use: three digits at least.
func recordID(num string) string {
	n := strings.TrimLeft(num, "0")
	for len(n) < 3 {
		n = "0" + n
	}
	return "ADR-" + n
}

// testRows are the Tests table's (file, name) pairs, written file::name.
func testRows(d adrdoc.Doc) []string {
	at := adrdoc.Find(adrdoc.SectionIn{Doc: d, Heading: "Tests"}).Index
	if at < 0 {
		return nil
	}
	var out []string
	for i, l := range d.Sections[at].Body {
		if i < 2 || !strings.HasPrefix(l, "|") {
			continue
		}
		c := cells(l)
		if len(c) < 2 {
			continue
		}
		name, file := strings.Trim(strings.TrimSpace(c[0]), "`"), strings.Trim(strings.TrimSpace(c[1]), "`")
		if name == "" || name == "—" || file == "—" {
			continue
		}
		out = append(out, file+"::"+name)
	}
	return out
}

// indexRows are the Task Index table's rows by task id.
func indexRows(d adrdoc.Doc) map[string]string {
	out := map[string]string{}
	at := adrdoc.Find(adrdoc.SectionIn{Doc: d, Heading: "Task Index"}).Index
	if at < 0 {
		return out
	}
	for _, l := range d.Sections[at].Body {
		if c := cells(l); strings.HasPrefix(l, "|") && len(c) > 0 {
			id := strings.TrimSpace(c[0])
			if taskID(id) {
				out[id] = l
			}
		}
	}
	return out
}

func taskID(s string) bool {
	if len(s) < 2 || s[0] != 'T' {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
