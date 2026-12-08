package report

import (
	"regexp"
	"strings"
)

// pyWhitespace is what Python's str.isspace() (and so re's \s on str) accepts.
const pyWhitespace = `\t\n\v\f\r\x{1c}-\x{1f} \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// taskFinding is record._TASK_FINDING with re.S and fullmatch: `<file>.md: T<n>: <rest>`.
var taskFinding = regexp.MustCompile(`(?s)\A([^` + pyWhitespace + `:]+\.md): (T\p{Nd}+): (.+)\z`)

type GroupIn struct{ Messages []string }
type GroupOut struct{ Messages []string }

// Group prints a finding several tasks raise once, `T1, T2: <finding>`, where it first came.
// A message no task raised, and one only one task raised, is as it was.
func Group(in GroupIn) GroupOut {
	type entry struct {
		plain string
		first string
		tasks []string
		rest  string
		group bool
	}
	var order []*entry
	groups := map[string]*entry{}
	for _, message := range in.Messages {
		m := taskFinding.FindStringSubmatch(message)
		if m == nil {
			order = append(order, &entry{plain: message})
			continue
		}
		g := groups[m[3]]
		if g == nil {
			g = &entry{first: message, rest: m[3], group: true}
			groups[m[3]] = g
			order = append(order, g)
		}
		seen := false
		for _, t := range g.tasks {
			seen = seen || t == m[2]
		}
		if !seen {
			g.tasks = append(g.tasks, m[2])
		}
	}
	out := make([]string, 0, len(order))
	for _, e := range order {
		switch {
		case !e.group:
			out = append(out, e.plain)
		case len(e.tasks) == 1:
			out = append(out, e.first)
		default:
			out = append(out, strings.Join(e.tasks, ", ")+": "+e.rest)
		}
	}
	return GroupOut{Messages: out}
}
