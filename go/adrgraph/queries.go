package adrgraph

import (
	"fmt"
	"sort"
	"strings"

	"adrlint/testlookup"
)

// Finding is one contradiction the corpus proves, or (Unproven) one place a query could not look.
type Finding struct {
	Query    string
	At       Loc
	A, B     string // the two nodes; B is "" when the contradiction is with the code (a skipped test, a moved fence)
	Msg      string
	Unproven bool
}

func (f Finding) String() string {
	b := f.B
	if b == "" {
		b = "-"
	}
	tag := f.Query
	if f.Unproven {
		tag = "UNPROVEN " + f.Query
	}
	return fmt.Sprintf("%s\t%s:%d\t%s\t%s\t%s", tag, f.At.File, f.At.Line, f.A, b, f.Msg)
}

func unproven(q string, at Loc, a, b, msg string) Finding {
	return Finding{Query: q, At: at, A: a, B: b, Msg: msg, Unproven: true}
}

// QueryIn is what every query reads: the graph, and a Reader for the files the corpus points at.
type QueryIn struct {
	Graph *Graph
	Read  Reader
	Memo  *testlookup.Memo
}

type QueryOut struct{ Findings []Finding }

var (
	activeWords   = map[string]bool{"pending": true, "partial": true, "blocked": true}
	deadTaskWords = map[string]bool{"withdrawn": true, "superseded": true, "abandoned": true, "cancelled": true, "rejected": true}
	deadRecWords  = map[string]bool{"withdrawn": true, "superseded": true, "rejected": true, "deprecated": true}
)

// active is a task still to be worked: a pending, partial or blocked status, in a record that is not dead.
func active(t *Task) bool { return activeWords[t.Status] && !deadRecWords[t.Rec.Status] }

func (t *Task) depAt() Loc { return Loc{t.Path, t.DepsLine} }

// Status: (a) a done task depends on a task that is not done; (b) an active task depends on a withdrawn or
// superseded task, or on a task of a dead record.
func Status(in QueryIn) QueryOut {
	var out QueryOut
	g := in.Graph
	for _, r := range g.Records {
		for _, t := range r.Tasks {
			for _, d := range t.Deps {
				dt := g.Task(t, d)
				if dt == nil {
					continue // Graph reports a dependency that names no task
				}
				switch {
				case t.Status == "done" && dt.Status == "":
					out.Findings = append(out.Findings, unproven("status", t.depAt(), t.Name(), dt.Name(), "a done task depends on a task whose status could not be read"))
				case t.Status == "done" && dt.Status != "done":
					out.Findings = append(out.Findings, Finding{Query: "status", At: t.depAt(), A: t.Name(), B: dt.Name(),
						Msg: fmt.Sprintf("a done task depends on a task whose status is %s (%s:%d)", dt.Status, dt.StatusAt.File, dt.StatusAt.Line)})
				case active(t) && deadTaskWords[dt.Status]:
					out.Findings = append(out.Findings, Finding{Query: "status", At: t.depAt(), A: t.Name(), B: dt.Name(),
						Msg: fmt.Sprintf("a %s task depends on a task whose status is %s", t.Status, dt.Status)})
				case active(t) && deadRecWords[dt.Rec.Status]:
					out.Findings = append(out.Findings, Finding{Query: "status", At: t.depAt(), A: t.Name(), B: dt.Name(),
						Msg: fmt.Sprintf("a %s task depends on a task of a %s record (%s:%d)", t.Status, dt.Rec.Status, dt.Rec.Path, dt.Rec.StatusLine)})
				}
			}
		}
	}
	return out
}

// Tests: (a) a done task names a test that is skipped, or missing, or whose file is missing; (b) two tasks' current
// locks hold different digests for the same test under the same hasher.
func Tests(in QueryIn) QueryOut {
	var out QueryOut
	type holder struct {
		task   *Task
		line   int
		digest string
	}
	locks := map[[3]string][]holder{}
	var keys [][3]string
	for _, r := range in.Graph.Records {
		for _, t := range r.Tasks {
			if t.Status == "done" {
				for _, row := range t.Tests {
					at := Loc{t.Path, row.Line}
					s := lookupTest(in.Memo, in.Read, row)
					switch s.State {
					case "skipped":
						out.Findings = append(out.Findings, Finding{Query: "tests", At: at, A: t.Name(), Msg: fmt.Sprintf("a done task names a skipped test (%s): %q in %s", s.Why, row.Name, row.File)})
					case "missing", "nofile":
						out.Findings = append(out.Findings, Finding{Query: "tests", At: at, A: t.Name(), Msg: fmt.Sprintf("a done task names a test that is not there: %s (%q)", s.Why, row.Name)})
					case "unproven":
						out.Findings = append(out.Findings, unproven("tests", at, t.Name(), "", s.Why+fmt.Sprintf(" (%q)", row.Name)))
					}
				}
			}
			var last *VEntry
			for i := range t.VLog {
				if t.VLog[i].LockSHA != "" {
					last = &t.VLog[i]
				}
			}
			if last == nil {
				continue
			}
			l, ok, why := readLock(in.Read, *last)
			if !ok {
				out.Findings = append(out.Findings, unproven("tests", Loc{t.Path, last.Line}, t.Name(), "", why))
				continue
			}
			for k, d := range l.Bodies {
				key := [3]string{l.Hasher, k[0], k[1]}
				if _, seen := locks[key]; !seen {
					keys = append(keys, key)
				}
				locks[key] = append(locks[key], holder{t, last.Line, d})
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool { return strings.Join(keys[i][:], "\x00") < strings.Join(keys[j][:], "\x00") })
	for _, k := range keys {
		hs := locks[k]
		for i := 1; i < len(hs); i++ {
			if hs[i].digest != hs[0].digest {
				out.Findings = append(out.Findings, Finding{Query: "tests", At: Loc{hs[i].task.Path, hs[i].line}, A: hs[i].task.Name(), B: hs[0].task.Name(),
					Msg: fmt.Sprintf("two locks of %q in %s differ (hasher %s): %s… here, %s… at %s:%d", k[2], k[1], k[0], hs[i].digest[:12], hs[0].digest[:12], hs[0].task.Path, hs[0].line)})
			}
		}
	}
	return out
}

type overlap struct {
	a, b  *Record
	files []string
}

// governOverlaps lists every pair of Accepted records whose Governs declarations both match a tracked file, with
// those files. Nothing when git's list could not be read.
func governOverlaps(g *Graph) []overlap {
	if !g.TrackedOK {
		return nil
	}
	type gov struct {
		rec   *Record
		match []func(string) bool
	}
	var govs []gov
	for _, r := range g.Records {
		if r.Status != "accepted" || len(r.Governs) == 0 {
			continue
		}
		gv := gov{rec: r}
		for _, d := range r.Governs {
			gv.match = append(gv.match, matcher(d))
		}
		govs = append(govs, gv)
	}
	type pair struct{ a, b int }
	shared := map[pair][]string{}
	var order []pair
	for _, p := range g.Tracked {
		var hit []int
		for i, gv := range govs {
			for _, m := range gv.match {
				if m(p) {
					hit = append(hit, i)
					break
				}
			}
		}
		for x := 0; x < len(hit); x++ {
			for y := x + 1; y < len(hit); y++ {
				k := pair{hit[x], hit[y]}
				if _, ok := shared[k]; !ok {
					order = append(order, k)
				}
				shared[k] = append(shared[k], p)
			}
		}
	}
	var out []overlap
	for _, k := range order {
		out = append(out, overlap{govs[k.a].rec, govs[k.b].rec, shared[k]})
	}
	return out
}

// Ownership: (a) two Accepted records govern a tracked file in common; (b) two active tasks cite overlapping
// line ranges of one file, or name the same identifier of one file in their Affected Files.
func Ownership(in QueryIn) QueryOut {
	var out QueryOut
	g := in.Graph
	if !g.TrackedOK {
		out.Findings = append(out.Findings, unproven("ownership", Loc{}, "-", "", "could not list the files git tracks, so Governs overlaps were not computed"))
	}
	for _, o := range governOverlaps(g) {
		out.Findings = append(out.Findings, Finding{Query: "ownership", At: Loc{o.a.Path, o.a.GovernsLine}, A: o.a.ID, B: o.b.ID,
			Msg: fmt.Sprintf("two Accepted records govern %d tracked file(s) in common, first %s (%s:%d)", len(o.files), o.files[0], o.b.Path, o.b.GovernsLine)})
	}
	type cite struct {
		task *Task
		p    Pointer
	}
	byFile := map[string][]cite{}
	type symHolder struct {
		task *Task
		line int
	}
	syms := map[string][]symHolder{}
	var files, symKeys []string
	for _, r := range g.Records {
		for _, t := range r.Tasks {
			if !active(t) {
				continue
			}
			for _, p := range t.Pointers {
				if _, ok := byFile[p.File]; !ok {
					files = append(files, p.File)
				}
				byFile[p.File] = append(byFile[p.File], cite{t, p})
			}
			seen := map[string]bool{}
			for _, a := range t.Affected {
				for _, f := range a.Files {
					for _, id := range a.Idents {
						k := f + "#" + id
						if seen[k] {
							continue
						}
						seen[k] = true
						if _, ok := syms[k]; !ok {
							symKeys = append(symKeys, k)
						}
						syms[k] = append(syms[k], symHolder{t, a.Line})
					}
				}
			}
		}
	}
	done := map[[2]string]bool{}
	for _, f := range files {
		cs := byFile[f]
		for i := 0; i < len(cs); i++ {
			for j := i + 1; j < len(cs); j++ {
				a, b := cs[i], cs[j]
				k := [2]string{a.task.Name(), b.task.Name() + "|" + f}
				if a.task == b.task || done[k] || a.p.From > b.p.To || b.p.From > a.p.To {
					continue
				}
				done[k] = true
				out.Findings = append(out.Findings, Finding{Query: "ownership", At: Loc{a.task.Path, a.p.Line}, A: a.task.Name(), B: b.task.Name(),
					Msg: fmt.Sprintf("two active tasks cite overlapping lines of %s: %d-%d and %d-%d (%s:%d)", f, a.p.From, a.p.To, b.p.From, b.p.To, b.task.Path, b.p.Line)})
			}
		}
	}
	for _, k := range symKeys {
		hs := syms[k]
		for i := 1; i < len(hs); i++ {
			out.Findings = append(out.Findings, Finding{Query: "ownership", At: Loc{hs[i].task.Path, hs[i].line}, A: hs[i].task.Name(), B: hs[0].task.Name(),
				Msg: fmt.Sprintf("two active tasks change the same symbol %s (%s:%d)", k, hs[0].task.Path, hs[0].line)})
		}
	}
	return out
}

// GraphQ: (a) a dependency cycle across records; (b) a dependency that names no task; (c) a README row naming no
// task file, a task file with no README row, a record with tasks and no README.
func GraphQ(in QueryIn) QueryOut {
	var out QueryOut
	g := in.Graph
	type edge struct {
		to *Record
		at Loc
	}
	edges := map[*Record][]edge{}
	for _, r := range g.Records {
		for _, t := range r.Tasks {
			for _, d := range t.Deps {
				dt := g.Task(t, d)
				if dt == nil {
					out.Findings = append(out.Findings, Finding{Query: "graph", At: t.depAt(), A: t.Name(), B: depName(r, d),
						Msg: fmt.Sprintf("Depends-on names %q, which is no task in the corpus", d.Raw)})
					continue
				}
				if dt.Rec != r {
					edges[r] = append(edges[r], edge{dt.Rec, t.depAt()})
				}
			}
		}
	}
	for _, scc := range sccs(g.Records, func(r *Record) []*Record {
		var to []*Record
		for _, e := range edges[r] {
			to = append(to, e.to)
		}
		return to
	}) {
		if len(scc) < 2 {
			continue
		}
		in := map[*Record]bool{}
		var ids []string
		for _, r := range scc {
			in[r] = true
			ids = append(ids, r.ID)
		}
		sort.Strings(ids)
		first := scc[0]
		for _, r := range scc {
			if r.N < first.N {
				first = r
			}
		}
		for _, e := range edges[first] {
			if in[e.to] {
				out.Findings = append(out.Findings, Finding{Query: "graph", At: e.at, A: first.ID, B: e.to.ID,
					Msg: "a dependency cycle across records: " + strings.Join(ids, " -> ")})
				break
			}
		}
	}
	for _, r := range g.Records {
		if r.Readme == nil {
			if len(r.Tasks) > 0 {
				out.Findings = append(out.Findings, Finding{Query: "graph", At: Loc{r.Tasks[0].Path, 1}, A: r.ID, B: r.Tasks[0].Name(), Msg: "a record with task files and no tasks/README.md"})
			}
			continue
		}
		rowOf := map[string]bool{}
		for _, row := range r.Readme.Rows {
			rowOf[row.ID] = true
			var t *Task
			for _, x := range r.Tasks {
				if x.ID == row.ID {
					t = x
				}
			}
			switch {
			case t == nil:
				out.Findings = append(out.Findings, Finding{Query: "graph", At: Loc{r.Readme.Path, row.Line}, A: r.ID + "/" + row.ID, B: r.ID, Msg: "a README row names a task with no task file"})
			case row.Link != "" && row.Link != t.Path:
				out.Findings = append(out.Findings, Finding{Query: "graph", At: Loc{r.Readme.Path, row.Line}, A: r.ID + "/" + row.ID, B: t.Name(), Msg: fmt.Sprintf("a README row links %s, the task file is %s", row.Link, t.Path)})
			}
		}
		for _, t := range r.Tasks {
			if !rowOf[t.ID] {
				out.Findings = append(out.Findings, Finding{Query: "graph", At: Loc{t.Path, 1}, A: t.Name(), B: r.ID, Msg: "a task file with no row in " + r.Readme.Path})
			}
		}
	}
	return out
}

func depName(r *Record, d Dep) string {
	if d.Rec == 0 {
		return r.ID + "/" + d.Task
	}
	return fmt.Sprintf("ADR-%03d/%s", d.Rec, d.Task)
}

// sccs is Tarjan's strongly connected components, in a deterministic order (records by number).
func sccs(nodes []*Record, next func(*Record) []*Record) [][]*Record {
	index, low := map[*Record]int{}, map[*Record]int{}
	on := map[*Record]bool{}
	var stack []*Record
	var out [][]*Record
	i := 0
	var visit func(v *Record)
	visit = func(v *Record) {
		index[v], low[v] = i, i
		i++
		stack = append(stack, v)
		on[v] = true
		for _, w := range next(v) {
			if _, seen := index[w]; !seen {
				visit(w)
				low[v] = min(low[v], low[w])
			} else if on[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] == index[v] {
			var c []*Record
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				on[w] = false
				c = append(c, w)
				if w == v {
					break
				}
			}
			out = append(out, c)
		}
	}
	for _, v := range nodes {
		if _, seen := index[v]; !seen {
			visit(v)
		}
	}
	return out
}

// Evidence: a done task whose last Verification Log entry carrying an acceptance digest names another digest than
// its Acceptance fence has now.
func Evidence(in QueryIn) QueryOut {
	var out QueryOut
	for _, r := range in.Graph.Records {
		for _, t := range r.Tasks {
			if t.Status != "done" {
				continue
			}
			var last *VEntry
			for i := range t.VLog {
				if t.VLog[i].Digest != "" {
					last = &t.VLog[i]
				}
			}
			switch {
			case !t.Fence:
				out.Findings = append(out.Findings, unproven("evidence", Loc{t.Path, t.AccLine}, t.Name(), "", "the Acceptance has no runnable fence, so no fence digest to compare"))
			case last == nil:
				out.Findings = append(out.Findings, unproven("evidence", Loc{t.Path, t.AccLine}, t.Name(), "", "no Verification Log entry carries an acceptance digest"))
			case last.Digest != t.Digest:
				out.Findings = append(out.Findings, Finding{Query: "evidence", At: Loc{t.Path, last.Line}, A: t.Name(),
					Msg: fmt.Sprintf("a done task's last logged acceptance digest %s… is not its fence's digest now, %s… (fence at line %d)", short(last.Digest), short(t.Digest), t.AccLine)})
			}
		}
	}
	return out
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// Queries names every query in its output order.
var Queries = []struct {
	Name string
	Run  func(QueryIn) QueryOut
}{
	{"status", Status}, {"tests", Tests}, {"ownership", Ownership}, {"graph", GraphQ}, {"evidence", Evidence},
}
