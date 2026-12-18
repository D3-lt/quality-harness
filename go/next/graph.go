package next

import (
	"sort"
	"strings"

	checksio "adrlint/checks/io"
	"adrlint/grammar"
)

// Readiness (adr-next 1118-1276, 1457-1502): the edges from Depends-on and Consumes/Produces, a foreign pointer's
// state, and the four buckets.

// foreignState is foreign_state: "done", "pending" or "unknown" for a task in another record. corpusDir "" is None.
func (r *run) foreignState(pointer, corpusDir string) string {
	found := qualifiedDep.MatchAt(SearchIn{Text: pointer})
	if !found.Found || corpusDir == "" || !r.isDir(corpusDir) {
		return "unknown"
	}
	number, want := pyInt(found.Group(1)), pyUpper(found.Group(2))
	for _, name := range r.glob(corpusDir) {
		got := checksio.RecordFileNumber(checksio.RecordFileNumberIn{Name: name})
		if got.Kind != "number" || got.Number != number {
			continue
		}
		tasks := pyJoin(withSuffix(pyJoin(corpusDir, name), ""), "tasks")
		if !r.isDir(tasks) {
			return "unknown"
		}
		var declaring []string
		declPath := ""
		for _, f := range r.glob(tasks) {
			if pyLower(f) == "readme.md" {
				continue
			}
			path := pyJoin(tasks, f)
			if !r.isFile(path) {
				if tidOf(f) == want {
					return "unknown"
				}
				continue
			}
			text := r.readNamed(path)
			if declaredID(f, text) == want {
				declaring = append(declaring, text)
				declPath = path
			}
		}
		if len(declaring) == 1 {
			text := declaring[0]
			if len(grammar.ConflictMarkers(grammar.ConflictMarkersIn{Text: text}).Lines) > 0 {
				return "unknown"
			}
			a := readEvidence(text)
			if terminal, _ := statusStops(a.header); terminal != nil {
				return "pending"
			}
			if _, foreign := foreignStop(text, number, true); foreign {
				return "pending"
			}
			root := r.gitRoot(tasks)
			if _, stop := r.humanStop(a, root); stop {
				return "pending"
			}
			if done, _ := r.isDone(declPath, text, a, root); done {
				return "done"
			}
			return "pending"
		}
		return "unknown"
	}
	return "unknown"
}

// foreignEdge is one (pointer, state) blockers could not bind to a local task.
type foreignEdge struct{ pointer, state string }

// blockers is blockers(infos, corpus_dir): the local edges of each task and its foreign ones.
func (r *run) blockers(set *taskSet, corpusDir string) (map[string]map[string]bool, map[string][]foreignEdge) {
	out := map[string]map[string]bool{}
	foreign := map[string][]foreignEdge{}
	for _, tid := range set.order {
		out[tid] = map[string]bool{}
	}
	noteForeign := func(part, tid string) {
		if state := r.foreignState(part, corpusDir); state != "done" {
			foreign[tid] = append(foreign[tid], foreignEdge{part, state})
		}
	}
	for _, tid := range set.order {
		inf := set.m[tid]
		if dep := inf.DependsOn; dep != "" && !strings.HasPrefix(pyLower(dep), "none") {
			var rest []string
			for _, part := range strings.Split(dep, ",") {
				part = pyStrip(part)
				switch {
				case part == "":
				case qualifiedDep.MatchAt(SearchIn{Text: part}).Found:
					noteForeign(part, tid)
				case adrWord.Search(SearchIn{Text: part}).Found:
					foreign[tid] = append(foreign[tid], foreignEdge{part, "unknown"})
				default:
					rest = append(rest, part)
				}
			}
			for _, m := range tidRE.FindAll(SearchIn{Text: pyUpper(strings.Join(rest, " "))}).Matches {
				d := m.Group(0)
				switch {
				case d == tid:
					foreign[tid] = append(foreign[tid], foreignEdge{d, "self"})
				case set.has(d):
					out[tid][d] = true
				default:
					foreign[tid] = append(foreign[tid], foreignEdge{d, "missing"})
				}
			}
		}
		if cons := inf.Consumes; cons != "" && !strings.HasPrefix(pyLower(cons), "none") {
			var unnamed []string
			for _, part := range strings.Split(cons, ",") {
				part = pyStrip(part)
				if part == "" {
					continue
				}
				if qualifiedDep.MatchAt(SearchIn{Text: part}).Found {
					noteForeign(part, tid)
					continue
				}
				ids := tidRE.FindAll(SearchIn{Text: pyUpper(part)}).Matches
				if len(ids) == 0 {
					unnamed = append(unnamed, part)
				}
				for _, m := range ids {
					d := m.Group(0)
					if set.has(d) && d != tid {
						out[tid][d] = true
					} else if !set.has(d) {
						foreign[tid] = append(foreign[tid], foreignEdge{d, "missing"})
					}
				}
			}
			tokens := map[string]bool{}
			for _, part := range unnamed {
				for _, t := range backtickToken.FindAllStringSubmatch(part, -1) {
					tokens[pyLower(t[1])] = true
				}
			}
			delete(tokens, "none")
			for _, other := range set.order {
				if other == tid {
					continue
				}
				for _, t := range backtickToken.FindAllStringSubmatch(set.m[other].Produces, -1) {
					if tokens[pyLower(t[1])] {
						out[tid][other] = true
						break
					}
				}
			}
		}
	}
	return out, foreign
}

// buckets is classify's answer.
type buckets struct{ ready, done, blocked, stopped []Info }

// classify is classify(infos, corpus_dir).
func (r *run) classify(set *taskSet, corpusDir string) buckets {
	blockedBy, foreign := r.blockers(set, corpusDir)
	ids := append([]string(nil), set.order...)
	sort.SliceStable(ids, func(i, j int) bool {
		return pyBigInt(ids[i][1:]).Cmp(pyBigInt(ids[j][1:])) < 0
	})
	var b buckets
	for _, tid := range ids {
		inf := set.m[tid]
		if inf.Done && inf.TerminalStop != nil {
			inf.StoppedBy = inf.TerminalStop
			b.stopped = append(b.stopped, inf)
			continue
		}
		if inf.Done {
			b.done = append(b.done, inf)
			continue
		}
		if inf.BlockedOn != nil {
			inf.StoppedBy = ptr("waiting on an outside event — " + *inf.BlockedOn)
			b.stopped = append(b.stopped, inf)
			continue
		}
		if inf.StoppedBy != nil {
			b.stopped = append(b.stopped, inf)
			continue
		}
		var open []string
		for d := range blockedBy[tid] {
			if dep := set.m[d]; !dep.Done || dep.TerminalStop != nil {
				open = append(open, d)
			}
		}
		sort.Strings(open)
		for _, e := range foreign[tid] {
			switch e.state {
			case "unknown":
				open = append(open, e.pointer+" (cannot evaluate)")
			case "missing":
				open = append(open, e.pointer+" (no such task in this record)")
			case "self":
				open = append(open, e.pointer+" (the task itself)")
			default:
				open = append(open, e.pointer)
			}
		}
		if len(open) > 0 {
			inf.BlockedBy, inf.hasBlockedBy = open, true
			b.blocked = append(b.blocked, inf)
		} else if inf.decision != nil {
			// Ask only after the work that could settle the question has landed.
			inf.StoppedBy = inf.decision
			b.stopped = append(b.stopped, inf)
		} else {
			b.ready = append(b.ready, inf)
		}
	}
	return b
}
