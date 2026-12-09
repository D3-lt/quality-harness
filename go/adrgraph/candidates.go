package adrgraph

import (
	"sort"
)

// Shared is one kind of node two tasks (or two records) both touch: up to MaxNodes of them, and how many in all.
type Shared struct {
	Kind  string   `json:"kind"` // test, file, symbol, spec, governs
	Nodes []string `json:"nodes"`
	Count int      `json:"count"`
}

// Candidate is a pair for a later judge: two nodes and what they share. It is a place to look, never a finding.
type Candidate struct {
	A      string   `json:"a"`
	B      string   `json:"b"`
	Shared []Shared `json:"shared"`
}

// MaxNodes caps the nodes listed per kind; Count keeps the whole number.
const MaxNodes = 5

type CandidatesIn struct {
	Graph *Graph
	// Live leaves out tasks that are withdrawn, superseded, abandoned, cancelled or rejected, or sit in a dead record.
	Live bool
}

type CandidatesOut struct{ Pairs []Candidate }

// taskNodes are the nodes one task touches, by kind.
func taskNodes(t *Task) map[string][]string {
	out := map[string][]string{}
	seen := map[string]bool{}
	add := func(kind, n string) {
		if !seen[kind+"\x00"+n] {
			seen[kind+"\x00"+n] = true
			out[kind] = append(out[kind], n)
		}
	}
	for _, r := range t.Tests {
		add("test", r.File+"::"+r.Name)
	}
	for _, a := range t.Affected {
		for _, f := range a.Files {
			add("file", f)
			for _, id := range a.Idents {
				add("symbol", f+"#"+id)
			}
		}
	}
	for _, p := range t.Pointers {
		add("file", p.File)
	}
	if t.Rec.Spec != "" {
		for _, c := range t.Covers {
			add("spec", t.Rec.Spec+"#"+c)
		}
	}
	return out
}

func dead(t *Task) bool { return deadTaskWords[t.Status] || deadRecWords[t.Rec.Status] }

// Candidates lists every pair of tasks in different records, or in one record, that share a test, a file, a symbol
// or a spec id, and every pair of Accepted records that govern a tracked file in common.
func Candidates(in CandidatesIn) CandidatesOut {
	type key struct{ a, b string }
	pairs := map[key]map[string]*Shared{}
	var order []key
	note := func(a, b, kind, node string) {
		if a > b {
			a, b = b, a
		}
		k := key{a, b}
		m, ok := pairs[k]
		if !ok {
			m = map[string]*Shared{}
			pairs[k] = m
			order = append(order, k)
		}
		s, ok := m[kind]
		if !ok {
			s = &Shared{Kind: kind}
			m[kind] = s
		}
		s.Count++
		if len(s.Nodes) < MaxNodes {
			s.Nodes = append(s.Nodes, node)
		}
	}
	index := map[string][]string{} // kind\x00node -> task names
	var nodeKeys []string
	for _, r := range in.Graph.Records {
		for _, t := range r.Tasks {
			if in.Live && dead(t) {
				continue
			}
			for kind, ns := range taskNodes(t) {
				for _, n := range ns {
					k := kind + "\x00" + n
					if _, ok := index[k]; !ok {
						nodeKeys = append(nodeKeys, k)
					}
					index[k] = append(index[k], t.Name())
				}
			}
		}
	}
	sort.Strings(nodeKeys)
	for _, k := range nodeKeys {
		ts := index[k]
		kind, node := split0(k)
		for i := 0; i < len(ts); i++ {
			for j := i + 1; j < len(ts); j++ {
				note(ts[i], ts[j], kind, node)
			}
		}
	}
	for _, o := range governOverlaps(in.Graph) {
		for _, f := range o.files {
			note(o.a.ID, o.b.ID, "governs", f)
		}
	}
	var out CandidatesOut
	sort.Slice(order, func(i, j int) bool {
		if order[i].a != order[j].a {
			return order[i].a < order[j].a
		}
		return order[i].b < order[j].b
	})
	kinds := []string{"test", "symbol", "spec", "file", "governs"}
	for _, k := range order {
		c := Candidate{A: k.a, B: k.b}
		for _, kind := range kinds {
			if s, ok := pairs[k][kind]; ok {
				c.Shared = append(c.Shared, *s)
			}
		}
		out.Pairs = append(out.Pairs, c)
	}
	return out
}

func split0(s string) (string, string) {
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return s[:i], s[i+1:]
		}
	}
	return s, ""
}
