package report

import (
	"fmt"
	"sort"
	"strings"

	"adrlint/corpus"
)

// Withdrawn is a task file the corpus withdrew and its Status word; advice about it is withheld.
type Withdrawn struct{ Name, Status string }

type RenderIn struct {
	Findings *Findings
	// AdrShown and TasksShown are the paths as printed (home shown as ~); empty TasksShown = no tasks dir.
	AdrShown   string
	TasksShown string
	// Identity is `adr-lint <version> (<plugin root>)`.
	Identity  string
	Withdrawn []Withdrawn // in the order main saw them
}

type RenderOut struct {
	Lines  []string // each one printed line, controls already written as escapes
	Exit   int      // 1 blocking, 3 unproven only, 0
	Status string   // FAIL, UNPROVEN or PASS
}

// Render is everything main prints after the checks, but the survival lines. It does not change Findings.
func Render(in RenderIn) RenderOut {
	f := in.Findings
	status, exit := "PASS", 0
	switch {
	case len(f.Blocking) > 0:
		status, exit = "FAIL", 1
	case len(f.Unproven) > 0:
		status, exit = "UNPROVEN", 3
	}
	advice, withheld, names := withhold(f.Advice, in.Withdrawn)

	var lines []string
	if f.Demotion != "" {
		lines = append(lines, "[strictFrom] "+oneLine(f.Demotion))
	}
	tasks := " (no tasks dir — ADR-level checks only; its Status is not checked against evidence here)"
	if in.TasksShown != "" {
		tasks = " + " + in.TasksShown
	}
	lines = append(lines, visible("["+status+"] "+in.AdrShown+tasks+" · "+in.Identity, ""))
	for _, e := range Group(GroupIn{Messages: f.Blocking}).Messages {
		lines = append(lines, visible("  "+e, ""))
	}
	for _, u := range Group(GroupIn{Messages: f.Unproven}).Messages {
		lines = append(lines, visible("  unproven: "+u, ""))
	}
	for _, a := range Group(GroupIn{Messages: advice}).Messages {
		lines = append(lines, visible("  advice: "+a, ""))
	}
	for _, name := range names {
		lines = append(lines, visible(fmt.Sprintf("  advice withheld: %s declares **Status:** `%s`, so %d authoring advisory line(s) about it were NOT shown — a task that will never be built does not need its sections or its fence improved. Blocking checks still ran.",
			name, in.statusOf(name), len(withheld[name])), ""))
	}
	return RenderOut{Lines: lines, Exit: exit, Status: status}
}

func (in RenderIn) statusOf(name string) string {
	status := ""
	for _, w := range in.Withdrawn { // dict(pairs): the last status of a name wins
		if w.Name == name {
			status = w.Status
		}
	}
	return status
}

// withhold moves advice owned by a withdrawn task out of sight: the owner is the first withdrawn name
// that prefixes the line with "<name>: ". It returns what stays, what is withheld per name, and the
// withheld names sorted by code point.
func withhold(advice []string, withdrawn []Withdrawn) (kept []string, withheld map[string][]string, names []string) {
	withheld = map[string][]string{}
	for _, a := range advice {
		owner := ""
		for _, w := range withdrawn {
			if strings.HasPrefix(a, w.Name+": ") {
				owner = w.Name
				break
			}
		}
		if owner == "" {
			kept = append(kept, a)
			continue
		}
		withheld[owner] = append(withheld[owner], a)
	}
	for name := range withheld {
		names = append(names, name)
	}
	sort.Strings(names)
	return kept, withheld, names
}

type PrintIn struct {
	Env   corpus.Env
	Lines []string
}

// Print writes each line and a newline to stdout through the Env, in one write.
func Print(in PrintIn) error {
	if len(in.Lines) == 0 {
		return nil
	}
	return in.Env.Write(corpus.WriteIn{Stream: corpus.Stdout, Text: strings.Join(in.Lines, "\n") + "\n"})
}
