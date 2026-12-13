package gates

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"adrlint/grammar/rows"
	"adrlint/textx"
)

type specOptions struct {
	mode, repo string
	collect    bool
	paths      []string
}

func (g gate) spec(args []string) int {
	usageError := func(msg string) int {
		fmt.Fprint(g.stderr, specUsage)
		fmt.Fprintln(g.stderr, "spec-verify: error:", msg)
		return 2
	}
	var options specOptions
	var unknown []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			options.paths = append(options.paths, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			options.paths = append(options.paths, arg)
			continue
		}
		flag, value, attached := strings.Cut(arg, "=")
		// Preserve argparse's unambiguous long-option abbreviations.
		if strings.HasPrefix(flag, "--") && len(flag) > 2 {
			for _, option := range []string{"--help", "--draft", "--spec", "--implemented", "--repo", "--collect"} {
				if strings.HasPrefix(option, flag) {
					flag = option
					break
				}
			}
		}
		if attached && flag != "--repo" {
			return usageError(fmt.Sprintf("argument %s: ignored explicit argument '%s'", flag, value))
		}
		switch flag {
		case "-h", "--help":
			if g.ci {
				return usageError("help does not run a check")
			}
			fmt.Fprint(g.out, usage[g.name])
			return 0
		case "--draft", "--spec", "--implemented":
			if options.mode != "" && options.mode != flag[2:] {
				return usageError("argument " + flag + ": not allowed with argument --" + options.mode)
			}
			options.mode = flag[2:]
		case "--repo":
			if !attached {
				i++
				if i >= len(args) || strings.HasPrefix(args[i], "-") && args[i] != "-" {
					return usageError("argument --repo: expected one argument")
				}
				value = args[i]
			}
			if g.ci && value == "" {
				return usageError("argument --repo: expected a directory")
			}
			options.repo = value
		case "--collect":
			options.collect = true
		default:
			unknown = append(unknown, arg)
		}
	}
	if len(options.paths) == 0 {
		return usageError("the following arguments are required: specs")
	}
	if len(unknown) > 0 {
		return usageError("unrecognized arguments: " + strings.Join(unknown, " "))
	}
	if options.mode == "" {
		options.mode = "spec"
	}
	if g.ci && options.repo != "" && !isDir(options.repo) {
		fmt.Fprintln(g.stderr, "[spec-verify] could not run: not a repository directory:", shown(options.repo))
		return int(ciCouldNotRun)
	}
	noWork := false
	worst := 0
	for _, path := range options.paths {
		body, err := readText(path)
		if err != nil {
			g.cannotRun(path, err)
			return 4
		}
		report := checkSpec(body, path, options)
		code := g.reportSpec(path, options.mode, report)
		// In CI a spec with no work must not mask a finding in another.
		if g.ci && code == int(ciNoWork) {
			noWork = true
			continue
		}
		worst = max(worst, code)
	}
	if noWork && worst == 0 {
		return int(ciNoWork)
	}
	return worst
}

var (
	specSections = []string{"Problem", "Goal", "Actors", "Use Cases", "Scenarios", "Facts", "Domain", "Contracts Touched", "Non-Goals", "Risks", "Open Questions", "Verify", "Grill Log (appendix)"}
	useCase      = regexp.MustCompile("^### UC-(" + digit + "+):")
	scenarioHead = regexp.MustCompile("^### UC" + digit + "+-S" + digit + "+")
	scenario     = regexp.MustCompile("^### UC(" + digit + "+)-S(" + digit + `+) \[(happy|failure)\] (.+?) \[@(draft|spec|implemented|retired)\]` +
		" (?:→|->) `([^`]+)`(?: +cmd:`([^`]+)`)?" + sp + "*$")
	factID      = regexp.MustCompile("^F-" + digit + "+$")
	grillNumber = regexp.MustCompile("^" + digit + "+$")
	unbound     = regexp.MustCompile("^[—–-]" + sp + "*to bind$")
)

type specReport struct {
	findings
	missing, failing, unrun []string
	noWork                  bool
}

type binding struct{ id, test, tag, cmd string }

func (b binding) unbound() bool { return unbound.MatchString(strip(b.test)) }

func (report *specReport) scenarios(secs map[string][]string) []binding {
	cases := map[string]map[string]bool{}
	for _, line := range secs["Use Cases"] {
		if m := useCase.FindStringSubmatch(line); m != nil {
			cases[m[1]] = map[string]bool{}
		}
	}
	if len(cases) == 0 {
		report.fail("no use cases found (### UC-<n>: headings)")
	}
	var items []binding
	for _, line := range secs["Scenarios"] {
		if !scenarioHead.MatchString(line) {
			continue
		}
		m := scenario.FindStringSubmatch(line)
		if m == nil {
			report.advise("scenario heading does not match grammar '### UCn-Sm [happy|failure] <title> [@tag] → `test`': " + strip(line))
			continue
		}
		b := binding{id: "UC" + m[1] + "-S" + m[2], tag: m[5], test: m[6], cmd: strip(m[7])}
		items = append(items, b)
		if kinds, ok := cases[m[1]]; ok {
			kinds[m[3]] = true
		} else {
			report.fail("scenario " + b.id + " references unknown UC-" + m[1])
		}
		if b.unbound() && b.tag != "draft" {
			report.fail(b.id + ": test '— to bind' only allowed with [@draft], has [@" + b.tag + "]")
		}
	}
	for _, uc := range keys(cases) {
		for _, kind := range []string{"failure", "happy"} {
			if !cases[uc][kind] {
				report.advise("UC-" + uc + " has no [" + kind + "] scenario")
			}
		}
	}
	return items
}

func specRows(lines []string) []rows.GfmRow {
	data := rows.GFMRows(rows.RowsIn{Lines: lines}).Rows
	for _, r := range data {
		for i, c := range r.Cells {
			r.Cells[i] = strings.ReplaceAll(c, `\|`, "|")
		}
	}
	return data
}

func (report *specReport) facts(secs map[string][]string) []binding {
	var facts []binding
	ids := map[string]bool{}
	for _, row := range specRows(secs["Facts"]) {
		cells := row.Cells
		if len(cells) <= 1 || !factID.MatchString(cells[0]) {
			continue
		}
		if len(cells) < 4 {
			report.advise("fact row too short (need ID|Assertion|Test|Tag): " + strip(row.Line))
			continue
		}
		id, tag := cells[0], cells[3]
		switch tag {
		case "@draft", "@spec", "@implemented", "@retired":
		default:
			report.fail(id + ": bad tag '" + tag + "'")
			continue
		}
		b := binding{id: id, test: strings.Trim(cells[2], tick), tag: tag[1:]}
		if len(cells) > 4 {
			b.cmd = strip(strings.Trim(cells[4], tick))
		}
		if b.unbound() && b.tag != "draft" {
			report.fail(id + ": test '— to bind' only allowed with @draft, has " + tag)
		}
		facts = append(facts, b)
		ids[id] = true
	}
	if len(facts) == 0 {
		report.fail("Facts table has no F-n rows")
	}
	lines, ok := secs["Grill Log (appendix)"]
	if !ok {
		lines = secs["Grill Log"]
	}
	for _, row := range specRows(lines) {
		cells := row.Cells
		if len(cells) < 3 || !grillNumber.MatchString(cells[0]) {
			continue
		}
		refs := strings.FieldsFunc(cells[2], func(r rune) bool { return r == ',' || textx.IsSpace(r) })
		if len(refs) == 0 {
			report.fail("Grill Log row " + cells[0] + ": Fact cell empty — cite a Fact ID or 'non-behavioral'")
		} else if slices.ContainsFunc(refs, func(ref string) bool { return ref != "non-behavioral" && !ids[ref] }) {
			report.fail("Grill Log row " + cells[0] + ": Fact cell '" + cells[2] + "' cites no known Fact ID and is not 'non-behavioral'")
		}
	}
	return facts
}

func specRoot(path, override string) string {
	if override != "" {
		return resolved(override)
	}
	dir := filepath.Dir(resolved(path))
	if root := gitRoot(dir); root != "" {
		return root
	}
	return dir
}

func checkSpec(body, path string, options specOptions) specReport {
	var r specReport
	secs := sections(body)
	for _, name := range specSections {
		if _, ok := secs[name]; !ok {
			r.advise("missing section: ## " + name)
		}
	}
	scenarios := r.scenarios(secs)
	items := append(r.facts(secs), scenarios...)
	if options.mode == "draft" {
		return r
	}
	open := 0
	for _, line := range secs["Open Questions"] {
		if stripped := strip(line); stripped != "" && !strings.HasPrefix(stripped, "<!--") {
			open++
		}
	}
	if open > 0 {
		r.fail(fmt.Sprintf("Open Questions not empty (%d line(s)) — required for Ready-for-ADR", open))
	}
	for _, item := range items {
		if item.tag == "draft" {
			r.fail(item.id + ": still @draft — bind a test (TDD red is fine) before Ready-for-ADR")
		}
	}
	root := specRoot(path, options.repo)
	stack := detectStack(root)
	for _, item := range items {
		if item.unbound() || item.tag == "draft" {
			continue
		}
		verdict, why := testExists(item.test, root, stack, options.collect)
		if item.tag == "retired" {
			if verdict == observed {
				r.advise(item.id + ": @retired, but its bound test still exists (" + item.test + ") — delete the test, or tag the row @implemented if the behaviour still holds")
			}
			continue
		}
		switch verdict {
		case unrun:
			r.unrun = append(r.unrun, item.id+": not checked — "+why)
		case unknown:
			r.unrun = append(r.unrun, item.id+": could not check — "+why)
		case absent:
			r.missing = append(r.missing, item.id+": bound test not found — "+why)
		}
	}
	if options.mode != "implemented" {
		return r
	}
	attempted := false
	for _, item := range items {
		if item.tag != "implemented" || item.unbound() {
			continue
		}
		attempted = true
		verdict, why := testRuns(item, root, stack)
		switch verdict {
		case failed:
			r.failing = append(r.failing, item.id+": test failing — "+why)
		case unrun:
			r.unrun = append(r.unrun, item.id+": not run — "+why)
		}
	}
	if !attempted {
		r.noWork = true
		r.advise("implemented mode ran no test: nothing is tagged @implemented with a bound test, so no test outcome was observed — only structure and test existence were checked")
	}
	return r
}

func (g gate) reportSpec(path, mode string, r specReport) int {
	// An observed failure outranks an unrun check within one spec.
	status, code := "PASS", 0
	switch {
	case len(r.failing) > 0:
		status, code = "FAIL", g.exit(3, ciFinding)
	case len(r.missing) > 0:
		status, code = "FAIL", g.exit(2, ciFinding)
	case len(r.failures) > 0:
		status, code = "FAIL", 1
	case len(r.unrun) > 0:
		status, code = "PARTIAL", 4
	case g.ci && r.noWork:
		status, code = "PARTIAL", int(ciNoWork)
	}
	fmt.Fprintf(g.out, "[%s] %s (mode: %s) · %s\n", status, shown(path), mode, g.identity())
	for _, group := range []struct {
		label string
		items []string
	}{
		{"STRUCT", r.failures}, {"NOTEST", r.missing}, {"RED", r.failing}, {"UNRUN", r.unrun}, {"advice", r.advice},
	} {
		for _, item := range group.items {
			fmt.Fprintf(g.out, "  %-6s  %s\n", group.label, item)
		}
	}
	return code
}
