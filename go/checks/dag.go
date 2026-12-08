package checks

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Edge is one ordering edge (before, after, reason).
type Edge struct {
	A      string `json:"a"`
	B      string `json:"b"`
	Reason string `json:"reason"`
}

// DagEdgesIn is dag_edges' input.
type DagEdgesIn struct {
	Tasks []Task `json:"tasks"`
}

// DagEdgesOut is dag_edges' output: edges in Python's order.
type DagEdgesOut struct {
	Edges []Edge `json:"edges"`
}

var backtickTok = regexp.MustCompile("(?s)`([^`]+)`")

func backtickTokens(s string) []string {
	var out []string
	for _, m := range backtickTok.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// DagEdges is dag_edges (adr-lint 2191).
func DagEdges(in DagEdgesIn) DagEdgesOut {
	order, infos := orderedTasks(in.Tasks)
	var edges []Edge
	seen := map[[2]string]bool{}
	add := func(a, b, reason string) {
		if _, ok := infos[a]; ok && a != b && !seen[[2]string{a, b}] {
			seen[[2]string{a, b}] = true
			edges = append(edges, Edge{a, b, reason})
		}
	}
	for _, tid := range order {
		inf := infos[tid]
		_, depLocal := splitDependencies(inf.Dep)
		for _, d := range wordTIDs(pyUpper(strings.Join(depLocal, " "))) {
			add(d, tid, fmt.Sprintf("%s Depends-on %s", tid, d))
		}
		cons := inf.Consumes
		if cons != "" && !strings.HasPrefix(pyLower(cons), "none") {
			_, consLocal := splitDependencies(cons)
			for _, d := range wordTIDs(pyUpper(strings.Join(consLocal, " "))) {
				add(d, tid, fmt.Sprintf("%s Consumes %s's output", tid, d))
			}
			ctoks := map[string]bool{}
			for _, part := range consLocal {
				if len(wordTIDs(pyUpper(part))) == 0 {
					for _, t := range backtickTokens(part) {
						ctoks[pyLower(t)] = true
					}
				}
			}
			delete(ctoks, "none")
			for _, other := range order {
				var hit []string
				for _, t := range backtickTokens(infos[other].Produces) {
					if ctoks[pyLower(t)] {
						hit = append(hit, pyLower(t))
					}
				}
				if len(hit) > 0 {
					sort.Strings(hit)
					add(other, tid, fmt.Sprintf("%s Consumes `%s` produced by %s", tid, hit[0], other))
				}
			}
		}
	}
	return DagEdgesOut{Edges: edges}
}

// FindCycleIn is find_cycle's input.
type FindCycleIn struct {
	Edges []Edge   `json:"edges"`
	Nodes []string `json:"nodes"`
}

// FindCycleOut holds the first cycle found (first node repeated last), or nil.
type FindCycleOut struct {
	Cycle []string `json:"cycle"`
}

// FindCycle is find_cycle (adr-lint 2244): depth-first from the sorted nodes.
func FindCycle(in FindCycleIn) FindCycleOut {
	adj := map[string][]string{}
	for _, e := range in.Edges {
		adj[e.A] = append(adj[e.A], e.B)
	}
	state := map[string]int{}
	var path []string
	var dfs func(n string) []string
	dfs = func(n string) []string {
		state[n] = 1
		path = append(path, n)
		for _, m := range adj[n] {
			if state[m] == 1 {
				at := 0
				for i, p := range path {
					if p == m {
						at = i
						break
					}
				}
				return append(append([]string{}, path[at:]...), m)
			}
			if state[m] == 0 {
				if c := dfs(m); c != nil {
					return c
				}
			}
		}
		state[n] = 2
		path = path[:len(path)-1]
		return nil
	}
	nodes := append([]string{}, in.Nodes...)
	sort.Strings(nodes)
	for _, n := range nodes {
		if state[n] == 0 {
			if c := dfs(n); c != nil {
				return FindCycleOut{Cycle: c}
			}
		}
	}
	return FindCycleOut{}
}

// parsePositions is parse_positions: the README's Wave or Order table as id -> number.
func parsePositions(text string) (mode string, pos map[string]string) {
	rows := gfmRows(pySplitlines(text))
	for at, head := range rows {
		h := pyLower(head.cells[0])
		if h != "wave" && h != "order" {
			continue
		}
		pos = map[string]string{}
		previous := head.index
		for _, row := range rows[at+1:] {
			if row.index != previous+1 {
				break
			}
			previous = row.index
			if allNd(row.cells[0]) && len(row.cells) > 1 {
				for _, tid := range wordTIDs(pyUpper(row.cells[1])) {
					pos[tid] = row.cells[0]
				}
			}
		}
		return h, pos
	}
	return "", map[string]string{}
}

// DagIn is check_dag's input.
type DagIn struct {
	Tasks      []Task `json:"tasks"`
	ReadmeText string `json:"readme_text"`
}

// CheckDag is check_dag (adr-lint 2294): a cycle, else the wave/order leveling.
func CheckDag(in DagIn) Findings {
	var out Findings
	edges := DagEdges(DagEdgesIn{Tasks: in.Tasks}).Edges
	order, _ := orderedTasks(in.Tasks)
	cyc := FindCycle(FindCycleIn{Edges: edges, Nodes: order}).Cycle
	if cyc != nil {
		why := map[[2]string]string{}
		for _, e := range edges {
			why[[2]string{e.A, e.B}] = e.Reason
		}
		var steps []string
		for i := 0; i < len(cyc)-1; i++ {
			s := cyc[i] + " → " + cyc[i+1]
			if r, ok := why[[2]string{cyc[i], cyc[i+1]}]; ok {
				s += " (" + r + ")"
			}
			steps = append(steps, s)
		}
		out.Blocking = append(out.Blocking, "tasks: dependency cycle: "+strings.Join(steps, ", "))
		return out
	}
	if in.ReadmeText == "" {
		return out
	}
	mode, pos := parsePositions(in.ReadmeText)
	for _, e := range edges {
		sa, oka := pos[e.A]
		sb, okb := pos[e.B]
		if !oka || !okb {
			continue
		}
		pa, pb := pyInt(sa), pyInt(sb)
		if pa.Cmp(pb) >= 0 {
			out.Blocking = append(out.Blocking, fmt.Sprintf("README.md: %s, but %s(%s)=%s ≤ %s(%s)=%s — %s must land in a strictly earlier %s",
				e.Reason, mode, e.B, pb, mode, e.A, pa, e.A, mode))
		}
	}
	return out
}
