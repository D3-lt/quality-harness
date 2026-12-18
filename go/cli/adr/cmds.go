package adr

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"adrlint/adrdoc"
	"adrlint/checks"
	tio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/next"
	"adrlint/testlookup"
)

// ---- new ----

type newIn struct{ Title string }

func (a *app) cmdNew(st *store, in newIn) (string, error) {
	if err := oneLine("the title", in.Title); err != nil {
		return "", err
	}
	recs, err := a.scan()
	if err != nil {
		return "", err
	}
	next := 1
	for _, r := range recs {
		if r.n >= next {
			next = r.n + 1
		}
	}
	id := recordID(strconv.Itoa(next))
	stem := id + "-" + slug(in.Title)
	p := filepath.Join(a.dir, stem+".md")
	date := a.env.Now(corpus.NowIn{}).Time.Format("2006-01-02")
	text := adrdoc.Emit(adrdoc.EmitIn{Doc: recordSkeleton(skeletonIn{ID: id, Title: in.Title, Date: date})}).Text
	return a.commit(st, []write{{path: p, text: text}}, fmt.Sprintf("%s: %s (Proposed)\n", id, a.relOf(p)))
}

// ---- task add ----

type taskAddIn struct{ Record, Title string }

func (a *app) cmdTaskAdd(st *store, in taskAddIn) (string, error) {
	if err := oneLine("the title", in.Title); err != nil {
		return "", err
	}
	recs, err := a.scan()
	if err != nil {
		return "", err
	}
	n, err := resolve(recs, in.Record, -1)
	if err != nil {
		return "", err
	}
	r := n.rec
	next := 1
	for _, t := range r.tasks {
		if t.n >= next {
			next = t.n + 1
		}
	}
	tid := "T" + strconv.Itoa(next)
	tp := filepath.Join(r.tasksDir(), tid+"-"+slug(in.Title)+".md")
	task := taskSkeleton(skeletonIn{ID: r.id, Task: tid, Title: in.Title})
	ws := []write{{path: tp, text: adrdoc.Emit(adrdoc.EmitIn{Doc: task}).Text}}

	var readme adrdoc.Doc
	rw := write{path: filepath.Join(r.tasksDir(), "README.md")}
	if r.readme != "" {
		d, old, err := a.parse(r.readme)
		if err != nil {
			return "", err
		}
		readme, rw.old, rw.exists = d, old, true
	} else {
		_, title, _ := strings.Cut(mustTitle(a, r.path), ": ")
		readme = readmeSkeleton(skeletonIn{ID: r.id, Title: title})
	}
	row, err := indexRow(tid, in.Title, "pending", "none — no spec", "`false`")
	if err != nil {
		return "", err
	}
	ap, err := adrdoc.AppendRow(adrdoc.AppendRowIn{Doc: readme, Heading: "Task Index", First: "ID", Row: row})
	if err != nil {
		return "", refuse("%s: %v", a.relOf(rw.path), err)
	}
	rw.text = adrdoc.Emit(adrdoc.EmitIn{Doc: ap.Doc}).Text
	ws = append(ws, rw)
	return a.commit(st, ws, fmt.Sprintf("%s/%s: %s (pending)\n", r.id, tid, a.relOf(tp)))
}

func mustTitle(a *app, p string) string {
	d, _, err := a.parse(p)
	if err != nil {
		return ""
	}
	return d.Title
}

func indexRow(id, title, status, covers, acceptance string) (string, error) {
	var cs []string
	for _, c := range []string{id, title, status, covers} {
		e, err := adrdoc.Cell(c)
		if err != nil {
			return "", refuse("%v", err)
		}
		cs = append(cs, e)
	}
	return adrdoc.Row(append(cs, acceptance)), nil
}

// ---- status set ----

type statusIn struct{ Node, Status string }

// The record's statuses are the lint's vocabulary (rows.StatusKind); the moves between them are this tool's: a
// pending record is accepted, rejected or withdrawn; a governing one is deprecated or withdrawn; a graveyard
// status is final. Superseded needs the record that supersedes it, which is the deferred supersede flow.
var recordMoves = map[string][]string{
	"draft":    {"proposed", "withdrawn"},
	"proposed": {"draft", "accepted", "rejected", "withdrawn"},
	"accepted": {"deprecated", "withdrawn"},
	"active":   {"deprecated", "withdrawn"},
}

// A task's statuses are the README vocabulary and the terminal words a task file carries (checks/readme.go).
var taskMoves = map[string][]string{
	"pending": {"partial", "blocked", "done", "withdrawn", "superseded", "abandoned", "cancelled"},
	"partial": {"pending", "blocked", "done", "withdrawn", "superseded", "abandoned", "cancelled"},
	"blocked": {"pending", "partial", "done", "withdrawn", "superseded", "abandoned", "cancelled"},
}

var terminalTask = map[string]bool{"withdrawn": true, "superseded": true, "abandoned": true, "cancelled": true}

func allowed(moves map[string][]string, from, to string) bool {
	for _, x := range moves[from] {
		if x == to {
			return true
		}
	}
	return false
}

func (a *app) cmdStatus(st *store, in statusIn) (string, error) {
	recs, err := a.scan()
	if err != nil {
		return "", err
	}
	n, err := resolve(recs, in.Node, 0)
	if err != nil {
		return "", err
	}
	to := strings.ToLower(strings.TrimSpace(in.Status))
	if n.task == nil {
		return a.recordStatus(st, n, to)
	}
	return a.taskStatus(st, n, to)
}

func (a *app) recordStatus(st *store, n node, to string) (string, error) {
	d, old, err := a.parse(n.rec.path)
	if err != nil {
		return "", err
	}
	from := rows.StatusWord(rows.WordIn{Value: rows.RecordStatus(rows.StatusIn{Text: old}).Value}).Word
	if to == "superseded" {
		return "", refuse("Superseded names the record that supersedes it: the supersede flow is deferred (docs/port/adr-crud.md)")
	}
	if !rows.StatusKind(rows.WordIn{Value: to}).Found {
		return "", refuse("%q is not a record status the lint reads (Draft, Proposed, Accepted, Rejected, Withdrawn, Deprecated)", to)
	}
	if !allowed(recordMoves, from, to) {
		return "", refuse("%s is %s; %s -> %s is not a legal move (from %s: %s)", n.name(), from, from, to, from, orNone(recordMoves[from]))
	}
	word := strings.ToUpper(to[:1]) + to[1:]
	sh, err := adrdoc.SetHeader(adrdoc.SetHeaderIn{Doc: d, Name: "Status", Value: word})
	if err != nil {
		return "", err
	}
	return a.commit(st, []write{{path: n.rec.path, old: old, exists: true, text: adrdoc.Emit(adrdoc.EmitIn{Doc: sh.Doc}).Text}},
		fmt.Sprintf("%s: %s -> %s\n", n.name(), from, word))
}

func orNone(xs []string) string {
	if len(xs) == 0 {
		return "none, it is final"
	}
	return strings.Join(xs, ", ")
}

func (a *app) taskStatus(st *store, n node, to string) (string, error) {
	if n.rec.readme == "" {
		return "", refuse("%s has no tasks/README.md, so a task has no status cell", n.rec.id)
	}
	td, told, err := a.parse(n.task.path)
	if err != nil {
		return "", err
	}
	rd, rold, err := a.parse(n.rec.readme)
	if err != nil {
		return "", err
	}
	row, ok := indexRows(rd)[n.task.id]
	if !ok {
		return "", refuse("%s lists no row for %s", a.relOf(n.rec.readme), n.task.id)
	}
	c := cells(row)
	if len(c) < 3 {
		return "", refuse("%s: the row of %s has no Status cell", a.relOf(n.rec.readme), n.task.id)
	}
	from := strings.ToLower(strings.TrimSpace(c[2]))
	if h := adrdoc.Header(adrdoc.HeaderIn{Doc: td, Name: "Status"}); h.Found {
		from = strings.ToLower(rows.StatusWord(rows.WordIn{Value: h.Value}).Word)
	}
	if _, known := taskMoves[to]; !known && !terminalTask[to] && to != "done" {
		return "", refuse("%q is not a task status (pending, partial, blocked, done, withdrawn, superseded, abandoned, cancelled)", to)
	}
	if !allowed(taskMoves, from, to) {
		return "", refuse("%s is %s; %s -> %s is not a legal move (from %s: %s)", n.name(), from, from, to, from, orNone(taskMoves[from]))
	}
	if to == "done" {
		if why := a.doneEvidence(n, told, td); why != "" {
			return "", refuse("%s cannot be done: %s", n.name(), why)
		}
	}
	if to == "blocked" && !adrdoc.Header(adrdoc.HeaderIn{Doc: td, Name: "Blocked-on"}).Found {
		return "", refuse("%s cannot be blocked without a **Blocked-on:** header naming the event it waits on", n.name())
	}
	newRow, err := setCell(row, 2, to)
	if err != nil {
		return "", err
	}
	rat := adrdoc.Find(adrdoc.SectionIn{Doc: rd, Heading: "Task Index"}).Index
	for i, l := range rd.Sections[rat].Body {
		if l == row {
			rd.Sections[rat].Body[i] = newRow
		}
	}
	ws := []write{}
	if terminalTask[to] {
		sh, err := adrdoc.SetHeader(adrdoc.SetHeaderIn{Doc: td, Name: "Status", Value: to, After: "Depends-on"})
		if err != nil {
			return "", err
		}
		ws = append(ws, write{path: n.task.path, old: told, exists: true, text: adrdoc.Emit(adrdoc.EmitIn{Doc: sh.Doc}).Text})
	}
	ws = append(ws, write{path: n.rec.readme, old: rold, exists: true, text: adrdoc.Emit(adrdoc.EmitIn{Doc: rd}).Text})
	return a.commit(st, ws, fmt.Sprintf("%s: %s -> %s\n", n.name(), from, to))
}

// A new completion claim needs digest-bound evidence and any required
// mutation. CompletionProblem also checks the latest result, lock and stops.
func (a *app) doneEvidence(n node, text string, d adrdoc.Doc) string {
	if why := a.requiredEvidence(text, d); why != "" {
		return why
	}
	return next.CompletionProblem(next.CompletionIn{Env: a.env, Root: a.top, Path: n.task.path, ID: n.task.id, Owner: n.rec.n, Text: text})
}

func (a *app) requiredEvidence(text string, d adrdoc.Doc) string {
	acc := adrdoc.Find(adrdoc.SectionIn{Doc: d, Heading: "Acceptance"}).Index
	if acc < 0 {
		return "it has no ## Acceptance section"
	}
	f := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Lines: d.Sections[acc].Body})
	if !f.Found {
		if strings.Contains(strings.ToLower(strings.Join(d.Sections[acc].Body, "\n")), "human-observed") && strings.Contains(sectionText(d, "Verification Log"), " · human-observed · ") {
			return ""
		}
		return "its Acceptance has no bash fence and its Verification Log no human-observed sign-off"
	}
	digest := grammar.AcceptanceDigest(grammar.AcceptanceDigestIn{Command: grammar.NormalizeAcceptance(grammar.NormalizeAcceptanceIn{Raw: f.Body}).Text}).Hex
	var log []string
	if at := adrdoc.Find(adrdoc.SectionIn{Doc: d, Heading: "Verification Log"}).Index; at >= 0 {
		log = d.Sections[at].Body
	}
	world := tio.World{Env: a.env, Root: a.top}
	latest := tio.LatestAcceptance(tio.LatestAcceptanceIn{Log: log, Digest: digest, Env: a.env, ObjectFormat: world.ObjectFormat})
	if !latest.HadDigestPass {
		bound := "acceptance-sha256:" + digest
		return "its Verification Log has no exit-0 entry of the current Acceptance fence (" + bound[:30] + "…); run adr-verify"
	}
	if tio.TaskNeedsMutant(tio.TaskNeedsMutantIn{Text: text}).Needs {
		killed := false
		for _, l := range strings.Split(sectionText(d, "Mutation Log"), "\n") {
			m := rows.MatchRow(rows.MatchIn{Kind: rows.MlogDigest, Line: strings.TrimSpace(l)})
			killed = killed || m.Matched && m.Groups["verdict"] == "killed" && m.Groups["exit"] != "0" && m.Groups["digest"] == digest
		}
		if !killed {
			return "its Mutation Log has no killed mutant bound to the current Acceptance fence; run adr-verify --mutant"
		}
	}
	return ""
}

func sectionText(d adrdoc.Doc, h string) string {
	if at := adrdoc.Find(adrdoc.SectionIn{Doc: d, Heading: h}).Index; at >= 0 {
		return strings.Join(d.Sections[at].Body, "\n")
	}
	return ""
}

// setCell replaces one cell of a row, leaving every other byte of the row as it was.
func setCell(row string, at int, value string) (string, error) {
	v, err := adrdoc.Cell(value)
	if err != nil {
		return "", refuse("%v", err)
	}
	var bounds []int // the byte offsets of the unescaped pipes
	for i := 0; i < len(row); i++ {
		if row[i] == '\\' {
			i++
			continue
		}
		if row[i] == '|' {
			bounds = append(bounds, i)
		}
	}
	if len(bounds) < at+2 || bounds[0] != 0 {
		return "", refuse("the row %q has no cell %d", row, at+1)
	}
	return row[:bounds[at]+1] + " " + v + " " + row[bounds[at+1]:], nil
}

// ---- link ----

type linkIn struct{ From, To string }

func (a *app) cmdLink(st *store, in linkIn) (string, error) {
	recs, err := a.scan()
	if err != nil {
		return "", err
	}
	from, err := resolve(recs, in.From, 1)
	if err != nil {
		return "", err
	}
	to, err := resolve(recs, in.To, 1)
	if err != nil {
		return "", err
	}
	if from.subject() == to.subject() {
		return "", refuse("a task cannot depend on itself")
	}
	d, old, err := a.parse(from.task.path)
	if err != nil {
		return "", err
	}
	for _, x := range dependsOn(from.rec, d) {
		if x == to.subject() {
			return "", refuse("%s already depends on %s", from.name(), to.name())
		}
	}
	// the whole corpus's task graph, with the new edge: a cycle anywhere through it is refused
	var edges []checks.Edge
	var nodes []string
	for _, r := range recs {
		for i := range r.tasks {
			t := r.tasks[i]
			s := node{rec: r, task: &t}.subject()
			nodes = append(nodes, s)
			td, _, err := a.parse(t.path)
			if err != nil {
				continue
			}
			for _, x := range dependsOn(r, td) {
				edges = append(edges, checks.Edge{A: x, B: s})
			}
		}
	}
	edges = append(edges, checks.Edge{A: to.subject(), B: from.subject()})
	if c := checks.FindCycle(checks.FindCycleIn{Edges: edges, Nodes: nodes}).Cycle; c != nil {
		return "", refuse("%s depends_on %s makes a cycle: %s", from.name(), to.name(), strings.Join(c, " -> "))
	}
	ref := to.task.id
	if to.rec.id != from.rec.id {
		ref = to.rec.id + "/" + to.task.id
	}
	value := ref
	if h := adrdoc.Header(adrdoc.HeaderIn{Doc: d, Name: "Depends-on"}); h.Found {
		if v := strings.ToLower(strings.Trim(h.Value, `" `)); v != "none" && v != "" {
			value = h.Value + ", " + ref
		}
	}
	sh, err := adrdoc.SetHeader(adrdoc.SetHeaderIn{Doc: d, Name: "Depends-on", Value: value})
	if err != nil {
		return "", err
	}
	return a.commit(st, []write{{path: from.task.path, old: old, exists: true, text: adrdoc.Emit(adrdoc.EmitIn{Doc: sh.Doc}).Text}},
		fmt.Sprintf("%s depends_on %s\n", from.name(), to.name()))
}

// ---- tests add ----

type testsAddIn struct{ Node, File, Name, Verifies, Steps string }

func (a *app) cmdTestsAdd(st *store, in testsAddIn) (string, error) {
	if err := oneLine("the test name", in.Name); err != nil {
		return "", err
	}
	if strings.Contains(in.Name, "`") || strings.Contains(in.File, "`") {
		return "", refuse("a test name or file with a backtick cannot sit in a code span")
	}
	recs, err := a.scan()
	if err != nil {
		return "", err
	}
	n, err := resolve(recs, in.Node, 1)
	if err != nil {
		return "", err
	}
	rel := filepath.ToSlash(filepath.Clean(in.File))
	if filepath.IsAbs(in.File) || strings.HasPrefix(rel, "../") {
		return "", refuse("the test file is a path inside the repository, relative to its top: %q", in.File)
	}
	src, err := a.read(filepath.Join(a.top, filepath.FromSlash(rel)))
	if err != nil {
		return "", refuse("the test file %s cannot be read: %v", rel, err)
	}
	if !definesTest(rel, src, in.Name) {
		return "", refuse("%s defines no test named %q", rel, in.Name)
	}
	d, old, err := a.parse(n.task.path)
	if err != nil {
		return "", err
	}
	for _, x := range testRows(d) {
		if x == rel+"::"+in.Name {
			return "", refuse("%s already lists %s", n.name(), x)
		}
	}
	verifies, steps := in.Verifies, in.Steps
	if verifies == "" {
		verifies = "—"
	}
	if steps == "" {
		steps = "—"
	}
	var cs []string
	for _, c := range []string{"`" + in.Name + "`", "`" + rel + "`", verifies, "—", steps} {
		e, err := adrdoc.Cell(c)
		if err != nil {
			return "", refuse("%v", err)
		}
		cs = append(cs, e)
	}
	at := adrdoc.Find(adrdoc.SectionIn{Doc: d, Heading: "Tests"}).Index
	if at < 0 {
		return "", refuse("%s has no ## Tests section", n.name())
	}
	// the template's placeholder row (every cell a dash or "not written yet") gives way to the first real one
	body := d.Sections[at].Body
	for i, l := range body {
		if c := cells(l); i >= 2 && strings.HasPrefix(l, "|") && len(c) > 1 && strings.TrimSpace(c[0]) == "—" && strings.TrimSpace(c[1]) == "—" {
			d.Sections[at].Body = append(append([]string{}, body[:i]...), body[i+1:]...)
			break
		}
	}
	ap, err := adrdoc.AppendRow(adrdoc.AppendRowIn{Doc: d, Heading: "Tests", First: "Test name", Row: adrdoc.Row(cs)})
	if err != nil {
		return "", refuse("%s: %v", n.name(), err)
	}
	return a.commit(st, []write{{path: n.task.path, old: old, exists: true, text: adrdoc.Emit(adrdoc.EmitIn{Doc: ap.Doc}).Text}},
		fmt.Sprintf("%s tests %s::%s\n", n.name(), rel, in.Name))
}

// definesTest asks the lint's own test reader whether the file defines the name.
func definesTest(rel, src, name string) bool {
	lower := strings.ToLower(rel)
	in := testlookup.ExtractIn{Text: src, Hasher: 2}
	switch {
	case strings.HasSuffix(lower, ".py"):
		in.Python = true
	case strings.HasSuffix(lower, ".go"):
		in.Go = true
	case strings.HasSuffix(lower, ".php"):
		in.PHP = true
	case strings.HasSuffix(lower, ".rs"):
		in.Rust = true
	case strings.HasSuffix(lower, ".sh") || strings.HasSuffix(lower, ".bats"):
		in.Shell = true
	case strings.HasSuffix(lower, ".swift"):
		in.Swift = true
	case testlookup.IsJSFamily(filepath.Ext(lower)):
		in.TS = strings.Contains(lower, ".ts")
		in.JSX = strings.HasSuffix(lower, "x")
	default:
		return false
	}
	for _, x := range testlookup.NewMemo().ExtractTestNames(in).Names {
		if x == name {
			return true
		}
	}
	return false
}

// ---- set-section ----

type setSectionIn struct{ Node, Section, Text string }

func (a *app) cmdSetSection(st *store, in setSectionIn) (string, error) {
	recs, err := a.scan()
	if err != nil {
		return "", err
	}
	n, err := resolve(recs, in.Node, 0)
	if err != nil {
		return "", err
	}
	d, old, err := a.parse(n.path())
	if err != nil {
		return "", err
	}
	sb, err := adrdoc.SetBody(adrdoc.SetBodyIn{Doc: d, Heading: in.Section, Text: in.Text})
	if err != nil {
		return "", refuse("%s: %v", n.name(), err)
	}
	return a.commit(st, []write{{path: n.path(), old: old, exists: true, text: adrdoc.Emit(adrdoc.EmitIn{Doc: sb.Doc}).Text}},
		fmt.Sprintf("%s: ## %s set\n", n.name(), in.Section))
}

// ---- normalize ----

type normalizeIn struct{ Path string }

func (a *app) cmdNormalize(st *store, in normalizeIn) (string, error) {
	resolved, err := a.env.Resolve(corpus.ResolveIn{Path: in.Path})
	if err != nil {
		return "", err
	}
	p := resolved.Path
	rel := a.relOf(p)
	if !a.structureFile(rel) {
		return "", refuse("%s is not a record, a task file or a tasks README of the corpus %s", in.Path, a.rel)
	}
	text, err := a.read(p)
	if err != nil {
		return "", refuse("%s cannot be read: %v", rel, err)
	}
	c := adrdoc.Canonical(adrdoc.CanonicalIn{Text: text})
	if c.Err != nil {
		return "", refuse("%s: %v: this file is left to a hand edit", rel, c.Err)
	}
	var out strings.Builder
	sha, indexed := st.shaOf(rel)
	switch {
	case c.Canonical && indexed && sha == sum(text):
		return rel + ": canonical, and the index already holds it\n", nil
	case !c.Canonical:
		out.WriteString(diff(diffIn{Path: rel, Old: text, New: c.Text, Exists: true}))
	default:
		fmt.Fprintf(&out, "%s: canonical; its bytes differ from what the index held (%s), read back as they are\n", rel, short(sha))
	}
	if a.opts.dry {
		out.WriteString("dry run: nothing written\n")
		return out.String(), nil
	}
	if !c.Canonical {
		if err := a.env.AtomicWrite(corpus.AtomicWriteIn{Path: p, Data: []byte(c.Text)}); err != nil {
			return out.String(), err
		}
		fmt.Fprintf(&out, "wrote %s\n", rel)
	}
	if err := a.refresh(st, map[string]bool{rel: true}); err != nil {
		return out.String(), err
	}
	if err := a.save(st); err != nil {
		return out.String(), err
	}
	fmt.Fprintf(&out, "%s: in the index at %s\n", rel, short(sum(c.Text)))
	return out.String(), nil
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	if s == "" {
		return "nothing"
	}
	return s
}

// ---- show ----

type showIn struct{ Node string }

func (a *app) cmdShow(st *store, in showIn) (string, error) {
	recs, err := a.scan()
	if err != nil {
		return "", err
	}
	n, err := resolve(recs, in.Node, 0)
	if err != nil {
		return "", err
	}
	// refreshed in memory and never saved: a read takes no lock and writes nothing
	if err := a.refresh(st, nil); err != nil {
		return "", err
	}
	s := n.subject()
	var lines []string
	emit := func(x stmt) {
		o := x.o
		if !x.iri {
			o = litOf(o)
		}
		lines = append(lines, fmt.Sprintf("%s %s %s %s .", x.s, x.p, o, a.wtNode))
	}
	for _, x := range st.mine[s] {
		emit(x)
	}
	var in2 []stmt
	for _, xs := range st.mine {
		for _, x := range xs {
			if x.iri && x.o == s {
				in2 = append(in2, x)
			}
		}
	}
	sort.Slice(in2, func(i, j int) bool { return in2[i].s+in2[i].p < in2[j].s+in2[j].p })
	for _, x := range in2 {
		emit(x)
	}
	if len(lines) == 0 {
		return "", refuse("%s is not in the index: its file was changed by hand before the index saw it; run `adr normalize %s`", s, a.relOf(n.path()))
	}
	return strings.Join(lines, "\n") + "\n" + a.stateLines(s), nil
}
