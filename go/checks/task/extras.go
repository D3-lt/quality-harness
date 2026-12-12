package task

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/report"
	"adrlint/testlookup"
)

// NamedText is one task file: its name and its text.
type NamedText struct{ Name, Text string }

// CheckReachability is check_reachability_consistency (adr-lint 1323): every task file declares ## Reachability or none.
func CheckReachability(files []NamedText, errs *report.Findings) {
	var have, missing []string
	for _, f := range files {
		if strings.Contains(f.Text, "## Reachability") {
			have = append(have, f.Name)
		} else {
			missing = append(missing, f.Name)
		}
	}
	if len(have) > 0 && len(have) != len(files) {
		sort.Strings(missing)
		errs.Append(fmt.Sprintf("%d of %d task files declare ## Reachability; these do not: %s. Either the whole task set uses the current template or none of it does — a half-migrated set is where a missing rung hides", len(have), len(files), strings.Join(missing, ", ")))
	}
}

var (
	commentOpen    = regexp.MustCompile(`^ {0,3}<!--`)
	indexDelimiter = reMust(`^[`, sp, `]*\|?[`, sp, `]*:?-+:?[`, sp, `]*(?:\|[`, sp, `]*:?-+:?[`, sp, `]*)*\|?[`, sp, `]*$`)
	listedRe       = reMust(`^\[?(T\p{Nd}+)\]?(?:\([^)]*\))?$`)
)

// CheckReadmeRowWidths is check_readme_row_widths (adr-lint 6415): a README row shorter than its header is said.
func CheckReadmeRowWidths(text string, errs *report.Findings) {
	var lines []string
	var fence fenceState
	comment := false
	for _, raw := range splitlines(text) {
		if comment {
			comment = !strings.Contains(raw, "-->")
			lines = append(lines, "")
			continue
		}
		if !fence.open() {
			if loc := commentOpen.FindStringIndex(raw); loc != nil {
				comment = !strings.Contains(raw[loc[1]:], "-->")
				lines = append(lines, "")
				continue
			}
		}
		was, fenceLine := fence.open(), false
		if was || !inlineBackticks(raw) {
			fence, fenceLine = markdownFenceState(raw, fence)
		}
		if was || fenceLine {
			lines = append(lines, "")
		} else {
			lines = append(lines, pyStrip(raw))
		}
	}
	byIndex := map[int]rows.GfmRow{}
	for _, r := range rows.GFMRows(rows.RowsIn{Lines: lines}).Rows {
		byIndex[r.Index] = r
	}
	var header []string
	haveHeader := false
	for i, line := range lines {
		row, ok := byIndex[i]
		if !ok {
			haveHeader = false
			continue
		}
		if row.Delimiter {
			continue
		}
		if next, ok := byIndex[i+1]; ok && next.Delimiter {
			header, haveHeader = row.Cells, true
			continue
		}
		if haveHeader && len(row.Cells) < len(header) {
			errs.Advise(fmt.Sprintf("README.md: row `%s` has %d cell(s) under the %d-column header `| %s |`, so a cell is missing. This index is derived: regenerate the row from the task files", line, len(row.Cells), len(header), strings.Join(header, " | ")))
		}
	}
	checkIndexShape(lines, errs)
}

// inlineBackticks is re.match(r"^ {0,3}`{3,}(?!`)[^`]*`", raw): a backtick run followed later by a backtick is inline code.
func inlineBackticks(raw string) bool {
	i := 0
	for i < len(raw) && i < 3 && raw[i] == ' ' {
		i++
	}
	j := i
	for j < len(raw) && raw[j] == '`' {
		j++
	}
	return j-i >= 3 && strings.Contains(raw[j:], "`")
}

func pipeCells(text string) []string {
	body := pyStrip(text)
	body = strings.TrimPrefix(body, "|")
	if strings.HasSuffix(body, "|") && !strings.HasSuffix(body, `\|`) {
		body = body[:len(body)-1]
	}
	var cells []string
	pos := 0
	for i := 0; i < len(body); i++ {
		if body[i] == '|' && (i == 0 || body[i-1] != '\\') {
			cells = append(cells, pyStrip(body[pos:i]))
			pos = i + 1
		}
	}
	return append(cells, pyStrip(body[pos:]))
}

func checkIndexShape(lines []string, errs *report.Findings) {
	var block []string
	for _, line := range append(append([]string(nil), lines...), "") {
		if strings.Contains(line, "|") && pyStrip(line) != "" {
			block = append(block, line)
			continue
		}
		var starts []int
		if len(block) > 0 {
			starts = []int{0}
			for at := 0; at < len(block)-1; at++ {
				if at != 0 && indexDelimiter.MatchString(block[at+1]) {
					starts = append(starts, at)
				} else if at == 0 && indexDelimiter.MatchString(block[1]) {
					// 0 is already a start
				}
			}
		}
		for at, start := range starts {
			end := len(block)
			if at+1 < len(starts) {
				end = starts[at+1]
			}
			checkIndexTable(block[start:end], errs)
		}
		block = nil
	}
}

func checkIndexTable(table []string, errs *report.Findings) {
	head := pipeCells(table[0])
	if !(len(head) > 0 && (pyLower(head[0]) == "id" || pyLower(head[0]) == "task")) {
		return
	}
	body := table[1:]
	if len(body) > 0 && indexDelimiter.MatchString(body[0]) {
		body = body[1:]
	} else {
		errs.Advise(fmt.Sprintf("README.md: row `%s` heads a table with no separator row (`|---|`) under it, so Markdown does not read it as a table. This index is derived: regenerate it from the task files", pyStrip(table[0])))
	}
	seen := map[string]bool{}
	for _, text := range body {
		cells := pipeCells(text)
		var id string
		if len(cells) > 0 {
			if m := listedRe.FindStringSubmatch(cells[0]); m != nil {
				id = m[1]
			}
		}
		if id == "" {
			continue
		}
		if seen[id] {
			errs.Advise(fmt.Sprintf("README.md: %s is listed twice in one table (`%s`), so the index says two things about one task. This index is derived: regenerate it from the task files", id, pyStrip(text)))
		} else {
			seen[id] = true
		}
	}
}

// StatusIn: the record's name and text, the README, and the claims of every task.
type StatusIn struct {
	Name, Text, Readme string
	Tasks              []checksio.Task
	Errors             *report.Findings
}

// CheckStatusAllowsExecution is check_status_allows_execution (adr-lint 3143): a task cannot be done under Proposed.
func CheckStatusAllowsExecution(in StatusIn) {
	done := checksio.ClaimedDoneIDs(checksio.ClaimedDoneIn{Readme: in.Readme, Tasks: in.Tasks})
	if len(done) == 0 {
		return
	}
	sorted := append([]string(nil), done...)
	sort.Strings(sorted)
	verb := "are"
	if len(sorted) == 1 {
		verb = "is"
	}
	st := rows.RecordStatus(rows.StatusIn{Text: in.Text})
	if !st.Found {
		in.Errors.Unprove(fmt.Sprintf("%s: %s %s marked done, and no Status could be read, so whether the decision was taken is unknown", in.Name, strings.Join(sorted, ", "), verb))
		return
	}
	if k := rows.StatusKind(rows.WordIn{Value: st.Value}); (k.Found && k.Kind == "pending") || rows.StatusWord(rows.WordIn{Value: st.Value}).Word == "rejected" {
		in.Errors.Append(fmt.Sprintf("%s: Status is '%s' but %s %s marked done — execution requires Accepted; either the decision was never taken or the record was never updated, and both are wrong to leave standing", in.Name, st.Value, strings.Join(sorted, ", "), verb))
	}
}

// ProducedIn supplies the tracked files only if a completed task names a symbol.
type ProducedIn struct {
	Tasks  []checksio.Task
	Readme string
	World  checksio.World
	Errors *report.Findings
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\(\))?$`)
var tickRe = regexp.MustCompile("`([^`]+)`")

// CheckProducedSymbols is check_produced_symbols (adr-lint 6351): a done task's Produces names nothing the tree holds.
func CheckProducedSymbols(in ProducedIn) {
	done := checksio.ClaimedDoneIDs(checksio.ClaimedDoneIn{Readme: in.Readme, Tasks: in.Tasks})
	if len(done) == 0 {
		return
	}
	byID := map[string]checksio.Task{}
	for _, t := range in.Tasks {
		byID[t.ID] = t
	}
	for _, tid := range done {
		inf, ok := byID[tid]
		if !ok {
			continue
		}
		produces, _ := headerVal(inf.Text, "Produces")
		if startsNone(pyStrip(produces)) {
			continue
		}
		for _, m := range tickRe.FindAllStringSubmatch(produces, -1) {
			token := pyStrip(m[1])
			if !identRe.MatchString(token) {
				continue
			}
			name := strings.TrimRight(token, "()")
			if name != "" && symbolAbsent(in.World, inf.Path, name) {
				errs := in.Errors
				errs.Advise(fmt.Sprintf("%s: %s is done and its **Produces:** names `%s`, which appears nowhere the repository tracks. Either the task produced it under another name and the header is stale, or it was never produced — the header is the only place that claim is written down", fileName(inf), tid, token))
			}
		}
	}
}

func fileName(t checksio.Task) string {
	if i := strings.LastIndex(t.Path, "/"); i >= 0 {
		return t.Path[i+1:]
	}
	return t.Path
}

// The gate searches ASCII identifiers in regular files below the tracked_text
// size limit. Neither UTF-8 replacement nor joining with newlines can create
// a match, so look in the bytes and stop as soon as we have a witness.
func symbolAbsent(w checksio.World, taskPath, name string) bool {
	if w.Root == "" {
		return false
	}
	list := w.Corpus.Tracked()
	if !list.OK {
		return false
	}
	needle := []byte(name)
	read := false
	contains := func(rel string) bool {
		abs := w.Root + "/" + rel
		st, err := w.Env.Stat(corpus.StatIn{Path: abs})
		if err != nil || !st.IsRegular || st.Size >= 4_000_000 {
			return false
		}
		data, err := w.Env.ReadFile(corpus.ReadFileIn{Path: abs})
		if err != nil {
			return false
		}
		read = true
		return bytes.Contains(data.Data, needle)
	}
	// A listed task is itself one of the files searched by tracked_text.
	// Its contents are usually already in the per-run file cache.
	if _, ok := list.Set[taskPath]; ok && contains(taskPath) {
		return false
	}
	for _, rel := range list.Paths {
		if rel != taskPath && contains(rel) {
			return false
		}
	}
	return read
}

// GoFencesIn: the tasks, and the world to list git's candidate test files from.
type GoFencesIn struct {
	World  checksio.World
	Tasks  []checksio.Task
	Errors *report.Findings
}

type osFS struct{ w checksio.World }

func (f osFS) Exists(p string) bool {
	_, err := f.w.Env.Stat(corpus.StatIn{Path: f.w.Root + "/" + p})
	return err == nil
}
func (f osFS) ReadFile(p string) (string, error) {
	out, err := f.w.Env.ReadFile(corpus.ReadFileIn{Path: f.w.Root + "/" + p})
	return corpus.DecodeReplace(out.Data), err
}

// CheckGoAcceptanceFences is check_go_acceptance_fences (adr-lint 5941): the two statically reachable Go-fence failures.
func CheckGoAcceptanceFences(in GoFencesIn) {
	type parsed struct {
		inf   checksio.Task
		fence testlookup.GoFence
	}
	var list []parsed
	for _, inf := range in.Tasks {
		if inf.Human || inf.AccAll == "" {
			continue
		}
		if o := testlookup.ParseGoAcceptance(testlookup.AcceptIn{Acc: inf.AccAll}); o.OK {
			list = append(list, parsed{inf, o.Fence})
		}
	}
	if len(list) == 0 {
		return
	}
	var names []string
	seen := map[string]bool{}
	for _, p := range list {
		for _, n := range p.fence.Required {
			if !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	var tracked []string
	if in.World.Corpus != nil && in.World.Root != "" {
		if t := in.World.Corpus.Tracked(); t.OK {
			tracked = t.Paths
			if tracked == nil {
				tracked = []string{}
			}
		}
	}
	defs := in.World.Lookup().GoDirectTestDefinitions(testlookup.DirectIn{FS: osFS{in.World}, Tracked: tracked, Names: names})
	if !defs.OK {
		for _, p := range list {
			in.Errors.Advise(fmt.Sprintf("%s: could not read git's candidate `*_test.go` files, so the Go Acceptance package/result check did NOT run — no claim is made about which package can produce its required PASS marker", fileName(p.inf)))
		}
		return
	}
	for _, p := range list {
		var shown []string
		for _, s := range p.fence.Scopes {
			shown = append(shown, "`"+s.Display+"`")
		}
		displays := strings.Join(shown, ", ")
		for _, name := range p.fence.Required {
			paths := defs.Found[name]
			selected := false
			for _, s := range p.fence.Scopes {
				for _, path := range paths {
					selected = selected || testlookup.GoPackageSelects(testlookup.SelectsIn{Scope: s, TestPath: path}).Selects
				}
			}
			if selected {
				continue
			}
			if len(paths) > 0 {
				var locs []string
				for _, path := range paths {
					locs = append(locs, "`"+path+"`")
				}
				in.Errors.Advise(fmt.Sprintf("%s: Go Acceptance requires `PASS: %s`, but literal package scope(s) %s do not select its tracked direct definition in %s — add that package scope or require a test the command selects", fileName(p.inf), name, displays, strings.Join(locs, ", ")))
			} else {
				in.Errors.Advise(fmt.Sprintf("%s: Go Acceptance requires `PASS: %s`, but source inspection found no tracked direct `func %s(` definition under literal package scope(s) %s; generated, build-tagged, wrapped, or runtime-created tests were not evaluated", fileName(p.inf), name, name, displays))
			}
		}
		if p.fence.RejectsNoTestFiles {
			in.Errors.Advise(fmt.Sprintf("%s: a load-bearing grep over the same Go output rejects Go's healthy `[no test files]` status, which is valid for a selected package containing no tests — retain the positive, exactly anchored PASS assertion or make the exclusion package-specific", fileName(p.inf)))
		}
	}
}

// CoverageIn: the ids the spec tags, and the ids tasks (and the record's own body) cover.
type CoverageIn struct {
	SpecIDs []string
	Covered []string
	Errors  *report.Findings
}

// CheckSpecCoverage is the spec coverage block of main (adr-lint 7332).
func CheckSpecCoverage(in CoverageIn) {
	have := map[string]bool{}
	for _, c := range in.Covered {
		have[c] = true
	}
	var missing []string
	for _, id := range in.SpecIDs {
		if !have[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		in.Errors.Append("spec coverage: no task Covers these @spec/@implemented IDs: " + strings.Join(missing, ", ") + " — uncovered facts block Accepted")
	}
}

var inlineCoversRe = regexp.MustCompile(`(?m)^\*\*Covers:\*\*[` + sp + `]*(.+)$`)

// InlineCovers is the F-/UC ids of the `**Covers:**` lines in a record's own body.
func InlineCovers(text string) []string {
	var parts []string
	for _, m := range inlineCoversRe.FindAllStringSubmatch(text, -1) {
		parts = append(parts, m[1])
	}
	return coversRe.FindAllString(strings.Join(parts, " "), -1)
}

// withdrawnOwner is unused here; kept out on purpose: the withheld advice is report's.
var _ = grammar.IDMatches
