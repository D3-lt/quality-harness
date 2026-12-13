package task

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"adrlint/checks"
	"adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/report"
	"adrlint/textx"
)

var (
	taskSections = []string{"Goal", "Affected Files", "Ordered Steps", "Acceptance", "Tests", "Invariants", "Risks", "Stop Condition", "Out of Scope", "Verification Log"}
	taskHeaders  = []string{"Depends-on", "Covers", "Produces", "Consumes"}
	archivePart  = regexp.MustCompile(`(?i)(?:^|[-_])archive[ds]?$`)
	coversRe     = regexp.MustCompile(`(F-\p{Nd}+|UC\p{Nd}+-S\p{Nd}+)`)
	step1Re      = reMust(`^[`, sp, `]*1\.`)
	awaitingRe   = regexp.MustCompile(`\?|;`)
	addWordRe    = regexp.MustCompile(`(?i)add`)
)

const (
	pathAdviseLen = 140
	archiveShift  = len("-archive")
)

// Info is check_task's info dict (adr-lint 2180 and task_lock_inputs 1727), the facts later checks read.
type Info struct {
	Name     string // path.name
	Rel      string // repository-relative path; the name when the file lies outside the root
	Text     string
	Dep      string
	Produces string
	Consumes string
	VLog     []string
	MLog     []string
	HasMLog  bool
	Human    bool
	// AccAll is the whole normalized fence ("" when none); AccFirst its first line, valid when HasAccFirst.
	AccAll      string
	AccFirst    string
	HasAccFirst bool
	Tests       []checksio.TestRef
	Adds        []string
	RestsOn     []string
	RestsState  RestsState
}

// IO is the task as the evidence checks of checks/io read it.
func (i Info) IO(id string) checksio.Task {
	ro := i.RestsOn
	if i.RestsState != RestsList {
		ro = nil
	}
	return checksio.Task{ID: id, Path: i.Rel, Text: i.Text, VLog: i.VLog, MLog: i.MLog, HasMLog: i.HasMLog, Human: i.Human,
		AccAll: i.AccAll, AccFirst: i.AccFirst, Tests: i.Tests, RestsOn: ro, RestsOnList: i.RestsState == RestsList}
}

// Plain is the task as the text checks of package checks read it.
func (i Info) Plain(id string) checks.Task {
	adds := append([]string(nil), i.Adds...)
	sort.Strings(adds)
	return checks.Task{ID: id, Dep: i.Dep, Produces: i.Produces, Consumes: i.Consumes, Adds: adds, Text: i.Text, HasText: true}
}

// CheckIn is one task file. Text is the file read with errors="replace"; Rel is empty when it lies outside the
// root; CorpusDir (repository-relative) is the record directory three levels up, valid when HasCorpusDir.
type CheckIn struct {
	World        checksio.World
	Records      checksio.Records
	Shell        Shell
	Name         string
	Rel          string
	CorpusDir    string
	HasCorpusDir bool
	Text         string
	AllStems     []string
	Today        rows.Date
	Errors       *report.Findings
}

// CheckOut: Covers are the F-/UC ids of **Covers:**; Info is nil for a file nobody can read.
type CheckOut struct {
	Covers []string
	Info   *Info
}

// lockInputs is task_lock_inputs: the Verification Log entries, the Tests table pairs, the human flag.
func lockInputs(secs map[string][]string) (vlog []string, tests []checksio.TestRef, human bool) {
	for _, ln := range grammar.UnfencedLines(grammar.UnfencedIn{Lines: secs["Verification Log"]}).Lines {
		if s := pyStrip(ln); strings.HasPrefix(s, "- ") {
			vlog = append(vlog, s)
		}
	}
	for _, r := range testsRows(secs["Tests"], false) {
		cells := r.cells
		if len(cells) < 2 || strings.HasPrefix(pyLower(cells[0]), "test name") {
			continue
		}
		nm, fl := firstBacktick.FindStringSubmatch(cells[0]), firstBacktick.FindStringSubmatch(cells[1])
		if nm != nil && fl != nil {
			tests = append(tests, checksio.TestRef{Name: pyStrip(nm[1]), Rel: pyStrip(fl[1])})
		}
	}
	return vlog, tests, strings.Contains(strings.Join(secs["Acceptance"], "\n"), "Acceptance is human-observed:")
}

func excerpt(text string) string {
	flat := strings.Join(strings.FieldsFunc(text, textx.IsSpace), " ")
	rs := []rune(flat)
	if len(rs) <= 60 {
		return flat
	}
	return string(rs[:59]) + "…"
}

// whereItStopped is where_it_stopped(pattern, line, width=70): where the grammar gave up.
func whereItStopped(kind rows.RowKind, line string) string {
	rs := []rune(line)
	for end := len(rs); end > 0; end-- {
		if rows.MatchRow(rows.MatchIn{Kind: kind, Line: string(rs[:end])}).Matched {
			tail := rs[end:]
			if len(tail) > 0 {
				if len(tail) > 70 {
					tail = tail[:70]
				}
				return fmt.Sprintf("matches up to character %d, then stops at: %s", end, string(tail))
			}
			break
		}
	}
	if len(rs) > 70 {
		rs = rs[:70]
	}
	return string(rs)
}

func rowOK(kind rows.RowKind, line string) bool {
	return rows.MatchRow(rows.MatchIn{Kind: kind, Line: line}).Matched
}

func containsExit0(b string) bool { return strings.Contains(b, "· exit 0 ·") }

// checkPathLength is check_task_path_length (adr-lint 1700): a path that would break a default Windows clone.
func checkPathLength(name, rel string, haveRoot bool, errs *report.Findings) {
	if !haveRoot || rel == "" {
		return
	}
	parts := strings.Split(rel, "/")
	archived := false
	for _, p := range parts[:len(parts)-1] {
		archived = archived || archivePart.MatchString(p)
	}
	shift := archiveShift
	if archived {
		shift = 0
	}
	length := runeLen(rel) + shift
	if length <= pathAdviseLen {
		return
	}
	later := ""
	if !archived {
		later = fmt.Sprintf(" (%d now, +%d once its record is retired into the `-archive` sibling adr-retire creates by default)", runeLen(rel), shift)
	}
	ceiling := fmt.Sprintf("so a checkout root longer than %d characters cannot clone this repository", 260-length)
	if length >= 260 {
		ceiling = "and this path is past MAX_PATH 260 on its own, so no checkout root can clone it without core.longpaths"
	}
	errs.Advise(fmt.Sprintf("%s: its repository path is %d characters%s, past %d. Windows MAX_PATH is 260 and a default Git for Windows does not set core.longpaths, %s (BACKLOG §231). A shorter task name keeps the ceiling where it is.", name, length, later, pathAdviseLen, ceiling))
}

// ignoredPaths is ignored_paths(root, candidates): which candidates git ignores, as path -> pattern. ok is false
// when git could not answer (Python's None).
func ignoredPaths(w checksio.World, cands []string) (map[string]string, bool) {
	if len(cands) == 0 {
		return map[string]string{}, true
	}
	if w.Root == "" {
		return nil, false
	}
	// check-ignore omits indexed paths. For a mixed request keep the original
	// call intact, including its diagnostics and any negated patterns.
	allTracked := true
	for _, rel := range cands {
		if !w.Corpus.IndexedPath(corpus.IndexedPathIn{Root: w.Root, Path: rel}).Proven {
			allTracked = false
			break
		}
	}
	if allTracked {
		return map[string]string{}, true
	}
	sorted := append([]string(nil), cands...)
	sort.Strings(sorted)
	out, err := w.Env.Git(corpus.GitIn{Dir: w.Root, Args: []string{"-c", "core.quotePath=false", "check-ignore", "-v", "-z", "--stdin"},
		Stdin: strings.Join(sorted, "\x00") + "\x00", Timeout: 30 * time.Second})
	if err != nil || (out.Code != 0 && out.Code != 1) {
		return nil, false
	}
	fields := strings.Split(out.Stdout, "\x00")
	found := map[string]string{}
	for i := 0; i < len(fields)-3; i += 4 {
		if fields[i+3] != "" {
			found[fields[i+3]] = fields[i+2]
		}
	}
	return found, true
}

// compactTask changes only missing-field advice. An ambiguous declaration
// leaves the standard checks in place.
func compactTask(name, text string, errs *report.Findings) bool {
	const key = "**Format:**"
	if !strings.Contains(text, key) {
		return false
	}
	lines := splitlines(text)
	if front := grammar.FrontmatterClose(grammar.FrontmatterCloseIn{Lines: lines}); front.Found {
		lines = lines[front.Index+1:]
	}
	seen, comment := false, false
	for _, line := range grammar.UnfencedLines(grammar.UnfencedIn{Lines: lines}).Lines {
		visible, inComment := withoutHTMLComments(line, comment)
		comment = inComment
		if hashHeading.MatchString(strings.TrimLeft(visible, " \t")) {
			break
		}
		if !strings.HasPrefix(visible, key) {
			continue
		}
		if seen || line != visible || strings.TrimRight(line, " \t") != key+" compact" {
			errs.Advise(name + ": use **Format:** compact once in the task header to opt in. Standard checks apply.")
			return false
		}
		seen = true
	}
	return seen
}

// CheckTask is check_task(path, all_stems, errors, root, tracked).
func CheckTask(in CheckIn) CheckOut {
	errs, name, text := in.Errors, in.Name, in.Text
	if strings.Contains(text, "\x00") {
		errs.AppendEvidence(name + ": holds NUL bytes, so it is not UTF-8 text (saved as UTF-16, or binary?) and no gate can read it. Save it as UTF-8.")
		return CheckOut{}
	}
	secs := sectionMap(text)
	vlog, tests, human := lockInputs(secs)
	if checksio.TaskLane(checksio.TaskLaneIn{Text: text}).Lane == "" {
		checkStepProofMap(name, text, secs, errs)
	}
	checkPathLength(name, in.Rel, in.World.Root != "", errs)
	compact := compactTask(name, text, errs)
	sections, headers := taskSections, taskHeaders
	if compact {
		sections = []string{"Goal", "Affected Files", "Acceptance", "Tests", "Verification Log", "Mutation Log"}
		headers = nil
	}
	for _, s := range sections {
		if _, ok := secs[s]; !ok {
			errs.Advise(fmt.Sprintf("%s: missing section ## %s", name, s))
		}
	}
	f := checks.CheckRepeatedHeadings(checks.RepeatedHeadingsIn{Name: name, Text: text, Blocking: []string{"Acceptance"}})
	addFindings(errs, f)
	addFindings(errs, checks.CheckUnterminatedFence(checks.FenceIn{Name: name, Text: text, Blocking: true}))
	addFindings(errs, checks.CheckConflictMarkers(checks.FenceIn{Name: name, Text: text, Blocking: true}))
	for _, h := range headers {
		if _, ok := headerVal(text, h); !ok {
			errs.Advise(fmt.Sprintf("%s: missing **%s:** header", name, h))
		}
	}
	state, declared := restsOn(text)
	mlogLines := secs["Mutation Log"]
	switch {
	case state == RestsUnreadable:
		line := "**Rests-on:**"
		for _, ln := range splitlines(text) {
			if strings.HasPrefix(ln, "**Rests-on:**") {
				line = ln
				break
			}
		}
		errs.Advise(fmt.Sprintf("%s: **Rests-on:** could not be read as a declaration of mechanisms — expected backticked names separated by commas, or `none — <reason>`. Got: %s", name, excerpt(line)))
	case state == RestsList && len(declared) > 0:
		count := map[string]int{}
		var dups []string
		for _, n := range declared {
			count[n]++
			if count[n] == 2 {
				dups = append(dups, n)
			}
		}
		sort.Strings(dups)
		for _, n := range dups {
			errs.Advise(fmt.Sprintf("%s: **Rests-on:** names `%s` more than once. A mechanism declared twice is counted twice, so what the record admits is unproven would be wrong in the direction that flatters it", name, n))
		}
	case state == RestsAbsent && anyDash(mlogLines) && !anyExit0Row(secs["Verification Log"]):
		errs.Advise(fmt.Sprintf("%s: carries a Mutation Log but no **Rests-on:** header, so `adr-verify --covers` cannot name which mechanism a killed mutant bound. Declare what the fence's claim rests on (the task template emits the header) and the next killed mutant can be bound to one of them", name))
	}
	acc := strings.Join(secs["Acceptance"], "\n")
	fence := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Text: acc})
	if !fence.Found && !strings.Contains(acc, "Acceptance is human-observed:") {
		found := ""
		if o := grammar.FirstFenceLine(grammar.FirstFenceLineIn{Text: acc}); o.Found && o.Line != "" {
			found = fmt.Sprintf("its fence opens with %s, which is not a runnable Acceptance fence — ", o.Line)
		}
		errs.Append(fmt.Sprintf("%s: ## Acceptance has no runnable fence (```bash, ```sh or ```shell) and no explicit 'Acceptance is human-observed:' sentence — %sprose acceptance is rejected", name, found))
	}
	type affRow struct{ line string }
	var aff []string
	var affCols []rows.Found
	for _, r := range rows.GFMTableRows(rows.ScanIn{Lines: secs["Affected Files"]}).Rows {
		if strings.Contains(r.Line, "`") {
			aff = append(aff, r.Line)
			affCols = append(affCols, r.Found)
		}
	}
	if len(aff) == 0 {
		errs.Advise(name + ": Affected Files table has no data rows (a row with a backticked path)")
	}
	passing := false
	for _, ln := range secs["Verification Log"] {
		s := pyStrip(ln)
		if strings.HasPrefix(s, "- ") && ((containsExit0(ln) && rowOK(rows.Vlog, s) && !checksio.RowIsLockSnapshot(ln)) || strings.Contains(ln, "· human-observed ·")) {
			passing = true
			break
		}
	}
	if passing {
		named := map[string]bool{}
		for _, ln := range aff {
			cells := rows.GFMTableCells(rows.CellsIn{Line: ln}).Cells
			if len(cells) > 0 {
				if pm := firstBacktick.FindStringSubmatch(cells[0]); pm != nil {
					named[pyStrip(pm[1])] = true
				}
			}
		}
		var list []string
		for n := range named {
			list = append(list, n)
		}
		asked, ok := ignoredPaths(in.World, list)
		if !ok && len(named) > 0 {
			errs.Advise(fmt.Sprintf("%s: could not ask git whether this task's Affected Files are ignored, so that check did NOT run — a path kept out of the commit by .gitignore would not have been reported here.", name))
		}
		var keys []string
		for k := range asked {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, n := range keys {
			pattern := asked[n]
			errs.Advise(fmt.Sprintf("%s: Affected Files names `%s`, and git IGNORES it (pattern `%s`). This task's acceptance passed against the worktree, so the evidence is real and the file is not in the commit — a clean clone does not have it. A pattern with no slash matches at every depth and matches directories; anchor it (`/%s`) if it was meant for one place.", name, n, pattern, strings.TrimLeft(pattern, "/")))
		}
	}

	adds := map[string]bool{}
	var addsList []string
	for k, ln := range aff {
		cells := rows.GFMTableCells(rows.CellsIn{Line: ln}).Cells
		column := 1
		if affCols[k].InTable && affCols[k].Col >= 0 {
			column = affCols[k].Col
		}
		if len(cells) > column && hasWord(cells[column], "add", true) {
			if pm := firstBacktick.FindStringSubmatch(cells[0]); pm != nil && !adds[pm[1]] {
				adds[pm[1]] = true
				addsList = append(addsList, pm[1])
			}
		}
	}
	var steps []string
	for _, ln := range secs["Ordered Steps"] {
		if step1Re.MatchString(ln) {
			steps = append(steps, ln)
		}
	}
	if len(steps) == 0 {
		if _, present := secs["Ordered Steps"]; !compact || present {
			errs.Advise(name + ": Ordered Steps has no '1.' numbered step — step 1 must establish the failing test (TDD red)")
		}
	} else if findWord(steps[0], []string{"tests", "test", "red", "fails", "failed", "failing", "failure", "fail"}, true) < 0 {
		errs.Advise(fmt.Sprintf("%s: Ordered Steps step 1 must establish the failing test (TDD red) — currently: %s", name, clipped(pyStrip(steps[0]), 80)))
	}
	if awaiting, ok := headerVal(text, "Awaiting-decision"); ok {
		value := pyStrip(awaiting)
		names := hasWord(value, "or", false) || hasWord(value, "versus", false) || hasWord(value, "vs", false) || awaitingRe.MatchString(value)
		if value == "" || !names {
			errs.Advise(name + ": **Awaiting-decision:** does not name the choice — it reads as \"waiting on a decision\", which is the prose state this header replaces. Give the reader the options (`X, or Y`) or the question, so the person who can settle it does not have to reconstruct it from the task")
		}
	}
	if blockedOn, _ := headerVal(text, "Blocked-on"); blockedOn != "" {
		sibling := ""
		for _, d := range grammar.WordTIDs(grammar.WordTIDsIn{Text: blockedOn}).IDs {
			for _, stem := range in.AllStems {
				if grammar.IDMatches(grammar.IDMatchesIn{ID: d, Stem: stem}).Matches {
					sibling = d
					break
				}
			}
			if sibling != "" {
				break
			}
		}
		if sibling != "" {
			errs.Append(fmt.Sprintf("%s: Blocked-on names `%s`, which is a task in this corpus — that is what **Depends-on:** is for. Blocked-on is for something nobody here can make happen sooner; a sibling task is work this team owns. Keeping both spellings for the same thing is how two headers drift apart.", name, sibling))
		} else if !namesACheck(blockedOn) {
			errs.Advise(fmt.Sprintf("%s: Blocked-on — this reader could not find a way to check whether the event has happened: `%s`. It looks for a backticked command, a trailing parenthetical holding one, or an explicit `checked by: <who>`; it cannot read prose, so this is 'I did not find one', not 'there is none'. If a reader could run something, name it — e.g. `commit <sha> is an ancestor of master (git merge-base --is-ancestor <sha> master)`. If only someone with other access can confirm it, say who with `checked by:`. A Blocked-on written as a mood becomes a second Stop Condition, and this corpus already has one of those per task.", name, clipped(pyStrip(blockedOn), 60)))
		}
	}
	dep, _ := headerVal(text, "Depends-on")
	sd := grammar.SplitDependencies(grammar.SplitDependenciesIn{Value: dep})
	key := checksio.TaskKey(name, text)
	for _, d := range sd.Local {
		if key == pyUpper(d) {
			errs.Append(fmt.Sprintf("%s: Depends-on '%s' names this task itself, so it could never become ready", name, d))
			continue
		}
		matched := false
		for _, s := range in.AllStems {
			matched = matched || grammar.IDMatches(grammar.IDMatchesIn{ID: d, Stem: s}).Matches
		}
		if !matched {
			errs.Append(fmt.Sprintf("%s: Depends-on '%s' matches no sibling task file", name, d))
		}
	}
	for _, d := range sd.Qualified {
		switch resolveQualifiedDep(in, d) {
		case resolveUnknown:
			errs.Advise(fmt.Sprintf("%s: Depends-on '%s' was NOT resolved — the corpus could not be listed from git, or a record in it could not be read. This is 'I could not look', not 'that record does not exist'", name, d))
		case resolveNo:
			errs.Append(fmt.Sprintf("%s: Depends-on '%s' names no record in this corpus, or a record with no such task — a cross-record dependency must resolve, for the same reason a cited ADR must", name, d))
		}
	}
	consumes, _ := headerVal(text, "Consumes")
	cd := grammar.SplitDependencies(grammar.SplitDependenciesIn{Value: consumes})
	if !strings.HasPrefix(pyLower(consumes), "none") {
		seen := map[string]bool{}
		for _, d := range grammar.WordTIDs(grammar.WordTIDsIn{Text: pyUpper(strings.Join(cd.Local, " "))}).IDs {
			if seen[d] {
				continue
			}
			seen[d] = true
			matched := false
			for _, s := range in.AllStems {
				matched = matched || grammar.IDMatches(grammar.IDMatchesIn{ID: d, Stem: s}).Matches
			}
			if !matched {
				errs.Advise(fmt.Sprintf("%s: Consumes names `%s`, which is no task in this record, so adr-next reports this task blocked on it: write `ADR-NNN-%s` for another record's task, or reword the prose", name, d, d))
			}
		}
	}
	sha := ""
	if len(vlog) > 0 {
		sha = in.World.ObjectFormat()
	}
	for _, b := range vlog {
		if !rowOK(rows.Vlog, b) {
			errs.Append(fmt.Sprintf("%s: Verification Log entry doesn't match the adr-verify grammar '- YYYY-MM-DD · <sha[*]|no-git> · exit N · `cmd` · acceptance-sha256:<64 hex>' (legacy no-digest rows remain parseable) (or '· human-observed · …'): %s", name, whereItStopped(rows.Vlog, b)))
		} else if p := rows.RowDateProblem(rows.DateProblemIn{Line: b, Today: in.Today, Env: in.World.Env}); p.Found {
			errs.Append(fmt.Sprintf("%s: Verification Log entry %s, so adr-verify did not write it: `%s`. Re-run `adr-verify <task.md>` rather than editing the log", name, p.Problem, clipped(b, 60)))
		} else if rs := rows.RowSha(rows.RowShaIn{Row: b}); !rows.ShaFits(rows.ShaFitsIn{Sha: rs.Sha, HasSha: rs.Found, Format: sha}).Fits {
			errs.Append(fmt.Sprintf("%s: Verification Log entry's sha `%s` is %d characters, and git prints at most 40 in this %s repository, so adr-verify did not write it: `%s`. Re-run `adr-verify <task.md>` rather than editing the log (ADR-088)", name, rs.Sha, runeLen(strings.TrimRight(rs.Sha, "*")), sha, clipped(b, 60)))
		}
	}
	var mlog []string
	for _, ln := range grammar.UnfencedLines(grammar.UnfencedIn{Lines: mlogLines}).Lines {
		if s := pyStrip(ln); strings.HasPrefix(s, "- ") {
			mlog = append(mlog, s)
		}
	}
	for _, b := range mlog {
		if !rowOK(rows.Mlog, b) {
			errs.Append(fmt.Sprintf("%s: Mutation Log entry doesn't match the adr-verify grammar: killed requires nonzero exit, survived requires exit 0, and inconclusive may use either · `file` · why. A mutation a PERSON performed, where the Acceptance contains a clause that cannot run, is written by `adr-verify --human-mutant` as '· human-observed · mutant killed · test exit N · `file` · line N · from `…` · to `…` · test `…` · why': %s", name, whereItStopped(rows.Mlog, b)))
		}
	}
	anyHuman := false
	for _, b := range mlog {
		anyHuman = anyHuman || rowOK(rows.MlogHuman, b)
	}
	if anyHuman && fence.Found {
		errs.Advise(name + ": a Mutation Log row records a mutation a PERSON performed, and this task's Acceptance is a runnable ```bash fence. That lane is for a fence that cannot run to completion — a clause whose precondition is not met, not a fence that is merely slow or inconvenient, since `adr-verify --mutant` on a slow fence still produces tool-written truth. Confirm it genuinely cannot complete, and say which clause blocks it in the row's own `why`, so the next reader does not have to re-derive it.")
	}
	_, hasMlogSection := secs["Mutation Log"]
	accAll, accFirst, haveFirst := "", "", false
	if fence.Found {
		accAll = grammar.NormalizeAcceptance(grammar.NormalizeAcceptanceIn{Raw: fence.Body}).Text
	}
	if accAll != "" {
		if ls := splitlines(accAll); len(ls) > 0 {
			accFirst, haveFirst = pyStrip(ls[0]), true
		}
	}
	if state == RestsList && len(declared) > 0 {
		if segs := assertionSegments(accAll); len(segs) > len(declared) {
			errs.Advise(fmt.Sprintf("%s: the Acceptance fence chains %d segments and declares %d name(s) in **Rests-on:**. A segment is not a mechanism — several can rest on one, and one can rest on several — so this is a count of places worth looking, not a finding about the fence. If they are the same mechanism, collapse the fence so the counts match; if not, add the missing Rests-on name. Leaving this unread is fail-open. If its claim rests on more than what is declared, naming the rest is what lets the gate say which of them nothing has proved", name, len(segs), len(declared)))
		}
	}
	if inert := inertNegatedGuards(accAll); len(inert) > 0 {
		cost := ""
		for _, b := range vlog {
			if containsExit0(b) && !checksio.RowIsLockSnapshot(b) {
				cost = " ⚠ This task carries exit-0 evidence: editing the fence changes its digest, and `done` is refused until `adr-verify` re-runs it against the new text."
				break
			}
		}
		wrapper := ""
		for _, loc := range shWrapperRe.FindAllStringIndex(accAll, -1) {
			if !wordBefore(accAll, loc[0]) {
				wrapper = " Inside an `sh -c '…'` wrapper the closing quote must stay AFTER `fi`."
				break
			}
		}
		fix := "`if grep -qE \"no tests to run|^FAIL|^--- FAIL\" out; then exit 1; fi`"
		unaccounted := unaccountedSegments(accAll)
		vacuity := vacuityChecks(accAll)
		switch {
		case len(vacuity) == 0 && len(unaccounted) == 0:
			errs.Append(fmt.Sprintf("%s: `%s` cannot fail this Acceptance fence, and nothing else in it checks that the run scored anything — a filter matching nothing passes it. POSIX `set -e` does not apply to a command whose status is inverted with `!`, so the guard is inert unless it is the fence's last command. Use %s.%s%s", name, inert[0], fix, wrapper, cost))
		case len(unaccounted) > 0 && len(vacuity) == 0:
			errs.Advise(fmt.Sprintf("%s: `%s` cannot fail this Acceptance fence, and no other segment was recognised as checking that the run scored anything — but `%s` is a command this gate cannot classify, so whether the fence is vacuous is UNPROVEN here, not established. If nothing in it fails on an empty run, use %s.%s%s", name, inert[0], unaccounted[0], fix, wrapper, cost))
		default:
			for _, g := range inert {
				errs.Advise(fmt.Sprintf("%s: `%s` cannot fail this Acceptance fence. POSIX `set -e` does not apply to a command whose status is inverted with `!`, so a negated guard that is not the fence's last command is inert — the script carries on and exits on whatever follows. It READS like the vacuity guard while checking nothing; the positive assertion beside it is what fails. The un-negated form costs nothing and does fail: %s.%s%s", name, g, fix, wrapper, cost))
			}
		}
	}
	if accAll != "" && in.Shell != nil {
		parsed := in.Shell.Syntax(SyntaxIn{Fence: accAll})
		switch parsed.Status {
		case "error":
			errs.Append(fmt.Sprintf("%s: the Acceptance fence does not parse (`bash -n`): %s. A fence that cannot run can never fail, and adr-verify would record its parse error as a failed run", name, parsed.Detail))
		case "unrun":
			errs.Advise(fmt.Sprintf("%s: UNRUN — the fence syntax check did not run here: %s. Whether this fence parses is unproven, not disproven", name, parsed.Detail))
		}
	}
	if bare := uncollectedBackgroundJobs(accAll); bare != "" {
		errs.Advise(fmt.Sprintf("%s: this Acceptance fence backgrounds work with `&` and collects it with a bare `%s`, so it CANNOT FAIL. Bash returns 0 from an argument-less `wait` whatever the children exited with, and `set -e`/`set -o pipefail` do not change that. Collect each status: `cmd1 & p1=$!; cmd2 & p2=$!; rc=0; for p in $p1 $p2; do wait $p || rc=1; done; exit $rc`", name, bare))
	}
	covers, _ := headerVal(text, "Covers")
	produces, _ := headerVal(text, "Produces")
	seen := map[string]bool{}
	var covered []string
	for _, m := range coversRe.FindAllString(covers, -1) {
		if !seen[m] {
			seen[m] = true
			covered = append(covered, m)
		}
	}
	info := &Info{Name: name, Rel: in.Rel, Text: text, Dep: dep, Produces: produces, Consumes: consumes, VLog: vlog, MLog: mlog,
		HasMLog: hasMlogSection, Human: human, AccAll: accAll, AccFirst: accFirst, HasAccFirst: haveFirst, Tests: tests,
		Adds: addsList, RestsOn: declared, RestsState: state}
	if info.Rel == "" {
		info.Rel = name
	}
	return CheckOut{Covers: covered, Info: info}
}

func anyDash(lines []string) bool {
	for _, ln := range lines {
		if strings.HasPrefix(pyStrip(ln), "- ") {
			return true
		}
	}
	return false
}

func anyExit0Row(lines []string) bool {
	for _, ln := range lines {
		if containsExit0(ln) && !checksio.RowIsLockSnapshot(ln) {
			return true
		}
	}
	return false
}

// addFindings puts a text check's findings into the collector as Python appends them.
func addFindings(errs *report.Findings, f checks.Findings) {
	for _, b := range f.Blocking {
		errs.Append(b)
	}
	for _, a := range f.Advice {
		errs.Advise(a)
	}
}

type resolved int

const (
	resolveYes resolved = iota
	resolveNo
	resolveUnknown
)

var (
	qualifiedRe   = reMust(`(?i)^ADR[-`, sp, `]?0*(\p{Nd}{1,4})[-/](T\p{Nd}+)$`)
	trailingJunk  = reMust(`[`, sp, `.]+$`)
	stemTaskRe    = regexp.MustCompile(`(?i)T[0-9]+`)
	taskPathParts = path.Join
)

func hasStemTaskID(stem string) bool {
	for _, loc := range stemTaskRe.FindAllStringIndex(stem, -1) {
		alnum := func(b byte) bool {
			return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
		}
		if (loc[0] == 0 || !alnum(stem[loc[0]-1])) && (loc[1] == len(stem) || !alnum(stem[loc[1]])) {
			return true
		}
	}
	return false
}

// resolveQualifiedDep is resolve_qualified_dep (adr-lint 507): whether `ADR-003-T4` names a record in this corpus
// that has that task; unknown when the corpus could not be listed.
func resolveQualifiedDep(in CheckIn, pointer string) resolved {
	m := qualifiedRe.FindStringSubmatch(pointer)
	if m == nil {
		return resolveNo
	}
	tracked := in.World.Corpus
	if in.World.Root == "" || tracked == nil || !in.HasCorpusDir || in.Records == nil {
		return resolveUnknown
	}
	list := tracked.Tracked()
	recs := in.Records.RecordFiles(checksio.RecordFilesIn{CorpusDir: in.CorpusDir})
	if !list.OK || !recs.OK {
		return resolveUnknown
	}
	prefix := ""
	if in.CorpusDir != "" && in.CorpusDir != "." {
		prefix = in.CorpusDir + "/"
	}
	number := digitsInt(m[1])
	task := m[2]
	unread := false
	for _, rec := range recs.Files {
		if rec.Number != number {
			continue
		}
		tasksPrefix := prefix + strings.TrimSuffix(rec.Name, path.Ext(rec.Name)) + "/tasks/"
		for _, entry := range list.Paths {
			if !strings.HasPrefix(entry, tasksPrefix) {
				continue
			}
			n := entry[len(tasksPrefix):]
			if n == "" || strings.Contains(n, "/") || !strings.HasSuffix(strings.ToLower(n), ".md") || strings.ToLower(n) == "readme.md" {
				continue
			}
			stem := n[:len(n)-3]
			if grammar.IDMatches(grammar.IDMatchesIn{ID: task, Stem: stem}).Matches {
				return resolveYes
			}
			if !hasStemTaskID(stem) {
				abs := path.Join(in.World.Root, entry)
				st, err := in.World.Env.Stat(corpus.StatIn{Path: abs})
				if err != nil || !st.IsRegular {
					unread = true
					continue
				}
				data, err := in.World.Env.ReadFile(corpus.ReadFileIn{Path: abs})
				if err != nil {
					unread = true
					continue
				}
				if checksio.TaskKey(n, corpus.DecodeReplace(data.Data)) == pyUpper(task) {
					return resolveYes
				}
			}
		}
	}
	if unread || unreadableNumbers(list.Paths, prefix)[number] {
		return resolveUnknown
	}
	return resolveNo
}

// unreadableNumbers is unreadable_record_numbers: record-named files with whitespace or dots after `.md`, by the
// number ADR-063's record_id gives the bare name.
func unreadableNumbers(paths []string, prefix string) map[int]bool {
	out := map[int]bool{}
	for _, e := range paths {
		if prefix != "" && !strings.HasPrefix(e, prefix) {
			continue
		}
		n := e[len(prefix):]
		bare := trailingJunk.ReplaceAllString(n, "")
		if bare == n || strings.Contains(n, "/") || !strings.HasSuffix(strings.ToLower(bare), ".md") {
			continue
		}
		if number, ok := checksio.RecordIDNumber(bare); ok {
			out[number] = true
		}
	}
	return out
}
