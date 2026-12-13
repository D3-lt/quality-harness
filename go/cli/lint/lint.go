package lint

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"adrlint/checks"
	adrcheck "adrlint/checks/adr"
	checksio "adrlint/checks/io"
	"adrlint/checks/task"
	"adrlint/corpus"
	"adrlint/grammar/rows"
	"adrlint/report"
	"adrlint/textx"
)

// exitNow is sys.exit: a panic value the record run recovers, so the nested branches read like Python's.
type exitNow struct{ code int }

func exit(code int) { panic(exitNow{code}) }

// command is what a worker sends to the writer: one record's output and what the writer must still do for it.
type command struct {
	Key     int      // slot: the record's position in the run; the writer releases commands in this order
	Text    string   // stdout and stderr in the order written
	Out     string   // stdout alone
	Err     string   // stderr alone
	Code    int      // exit code
	Survive *survive // nil when the run ended before the verdict
}

// survive is the writer's part of one record: fold the advice into the note, print the survival lines.
type survive struct {
	Start         string // the record's directory
	Key           string // the record's path in the repository
	Advice        []string
	Want          bool
	TaskReadError string `json:",omitempty"` // direct output treats an unreadable task list as empty
}

type lintIn struct {
	Args []string
	Key  int
}

// lint is one record run: the command side. It reads only the read models in sh and writes only into its own sink.
func (sh *shared) lint(in lintIn) (cmd command) {
	sink := &sinkEnv{Env: sh.env}
	cmd.Key = in.Key
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(exitNow); ok {
				cmd.Code = e.code
			} else { // a Go panic is never exit 1 silently (00-index 7.4): could not run, exit 2
				sink.err.WriteString(fmt.Sprintf("[adr-lint] could not run: internal error — %v\n", r))
				sink.both.WriteString(fmt.Sprintf("[adr-lint] could not run: internal error — %v\n", r))
				cmd.Code = 2
			}
		}
		cmd.Text = sink.both.String()
		cmd.Out, cmd.Err = sink.out.String(), sink.err.String()
	}()
	cmd.Survive = sh.run(in, sink)
	cmd.Code = sink.code
	return cmd
}

func (s *sinkEnv) print(text string) {
	s.Write(corpus.WriteIn{Stream: corpus.Stdout, Text: text + "\n"})
}
func (s *sinkEnv) eprint(text string) {
	s.Write(corpus.WriteIn{Stream: corpus.Stderr, Text: text + "\n"})
}

var (
	inlineTasks = regexp.MustCompile(`(?m)^#{2,4}[ \t\v\f\r]+T[0-9]+\b`)
	adrStem     = regexp.MustCompile(`^ADR-[0-9]+`)
	adrDirName  = regexp.MustCompile(`(?i)^(?:adr[-_]?)?0*([0-9]{1,4})\b`)
	doneWord    = regexp.MustCompile(`(?i)done`)
	datePrefix  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}`)
)

// siblingNumber is `re.match(r"(?!\d{4}-\d{2}-\d{2})(?:adr[-_]?)?0*(\d{1,4})\b", name, re.I)`.
func siblingNumber(name string) (string, bool) {
	if datePrefix.MatchString(name) {
		return "", false
	}
	m := adrDirName.FindStringSubmatch(name)
	if m == nil {
		return "", false
	}
	return strings.TrimLeft(m[1], "0"), true
}

func readFailure(sink *sinkEnv, path string, err error) string {
	return fmt.Sprintf("[adr-lint] could not run: %s — %s", oneLine(homeShown(sink, path)), oneLine(osReason(err)))
}

func (sh *shared) couldNotRun(sink *sinkEnv, path string, err error) {
	sink.eprint(readFailure(sink, path, err))
	exit(2)
}

// run is main() (adr-lint 6978-7420). It returns what the writer still owes the record.
func (sh *shared) run(in lintIn, sink *sinkEnv) *survive {
	args := append([]string(nil), in.Args...)
	changed, lockDrift := "", false
	if len(args) > 0 && args[0] == "--lock-drift" {
		if len(args) != 4 || strings.HasPrefix(args[1], "--") || strings.HasPrefix(args[2], "--") || args[3] == "" {
			sink.eprint("usage: adr-lint --lock-drift ADR.md TASKS_DIR REPO_RELATIVE_TEST")
			exit(2)
		}
		changed, lockDrift = args[3], true
		args = args[1:3]
	}
	has := func(f string) bool {
		for _, a := range args {
			if a == f {
				return true
			}
		}
		return false
	}
	if has("--version") {
		sink.print(sh.identity())
		exit(0)
	}
	if has("--help") || has("-h") {
		sink.print(usageText)
		exit(0)
	}
	for _, a := range args {
		if strings.HasPrefix(a, "--") && a != "--advice-survival" {
			sink.eprint("unknown option: " + oneLine(a))
			exit(1)
		}
	}
	want := has("--advice-survival")
	var positional []string
	for _, a := range args {
		if !strings.HasPrefix(a, "--") {
			positional = append(positional, a)
		}
	}
	if len(positional) == 0 {
		sink.print(usageText)
		exit(1)
	}
	adr := pyPath(positional[0])
	if !exists(sink, adr) {
		sink.print("ADR not found: " + oneLine(adr))
		exit(1)
	}
	if isDir(sink, adr) {
		sh.directoryBranch(sink, adr)
	}
	sh.refuseIrregular(sink, adr)
	data, err := sink.ReadFile(corpus.ReadFileIn{Path: adr})
	if err != nil {
		sh.couldNotRun(sink, adr, err)
	}
	text := readNamed(data.Data)
	adrName, parent := pyName(adr), pyParent(adr)
	root := gitRoot(sink, parent)
	rec := recognisedAsRecord(sink, adr, text, root)
	if !rec.OK {
		sink.print(fmt.Sprintf("not-recognised: %s is not named ADR-<n> and does not read as a record (a Status, and a `## Context` or `## Decision` heading; a `**Status:**` line whose status adr-lint recognises, unless it sits under an `adr` or `decisions` directory), so nothing here was checked. This is not a finding about that file — `adr-lint` reads one record at a time, and a backlog, a README, a report or a pre-registration kept beside the records is not one. `adr-debt <corpus-dir>` reads a whole directory. This file: %s.",
			oneLine(adr), strings.Join(notRecognisedBecause(rec), "; ")))
		exit(2)
	}
	errs := &report.Findings{}
	unlisted := &checksio.Unlisted{}
	world := checksio.World{Env: sh.env, Unlisted: unlisted}
	corpusDir, inTree := "", false
	if root != "" {
		c := sh.corpusFor(root)
		_ = c.Tracked() // listed ONCE for the whole run: a sync.Once in the shared Corpus
		world = checksio.World{Env: sh.env, Corpus: c, Root: filepath.ToSlash(root), Run: sh.runFor(root), Unlisted: unlisted}
		corpusDir, inTree = sh.relToRoot(sink, root, parent)
	}
	if lockDrift {
		tasks := pyPath(positional[1])
		sh.lockDrift(sink, world, adr, tasks, changed)
	}

	if cutoff, ok := strictFrom(sink, root, errs); ok {
		number, have := adrNumber(adrName, text)
		switch {
		case !have:
			errs.Advise(fmt.Sprintf("strictFrom is ADR-%04d but this record's number could not be read from its filename or title, so it is checked in full", cutoff))
		case number < cutoff:
			errs.Demotion = fmt.Sprintf("ADR-%04d predates strictFrom ADR-%04d; evidence checks still block", number, cutoff)
		}
	}
	spec := adrcheck.Check(adrcheck.In{Name: adrName, Path: adr, Dir: parent, Text: text, World: world, Env: sink, Errors: errs})

	var tasksDir, skippedError string
	if len(positional) > 1 {
		tasksDir = pyPath(positional[1])
		if !isDir(sink, tasksDir) {
			sink.print("tasks dir not found: " + oneLine(tasksDir))
			exit(1)
		}
	} else {
		cands := []string{pyJoin(parent, "tasks"), pyJoin(withSuffix(adr, ""), "tasks")}
		if m := adrStem.FindString(pyStem(adrName)); m != "" {
			cands = append(cands, pyJoin(pyJoin(parent, m), "tasks"))
		}
		inline := inlineTasks.MatchString(text)
		for _, cand := range cands {
			if !isDir(sink, cand) {
				continue
			}
			if inline {
				found, err := anyNonReadme(sink, cand)
				// The direct gate skips an unlistable candidate. Retain the
				// failure for CI even when another candidate is readable.
				if err != nil && skippedError == "" {
					skippedError = readFailure(sink, cand, err)
				}
				if !found {
					continue
				}
			}
			tasksDir = cand
			break
		}
	}

	var withdrawn []report.Withdrawn
	var taskReadError string
	var allCovers []string
	if tasksDir == "" {
		sh.noTasksAdvice(errs, world, adrName, text)
	} else {
		adrRel := ""
		if root != "" {
			adrRel, _ = sh.relToRoot(sink, root, adr)
		}
		var covers []string
		withdrawn, covers, taskReadError = sh.tasksBranch(tasksIn{sink: sink, errs: errs, world: world, root: root, tasksDir: tasksDir, adrName: adrName, adrText: text, adrRel: adrRel})
		allCovers = covers
	}
	if taskReadError == "" {
		taskReadError = skippedError
	}
	sh.recordWideChecks(sink, errs, world, inTree, corpusDir, adrName, text)
	// Spec coverage (adr-lint 7332): the ids the record's spec tags, against what tasks (and the record's own body) cover.
	if spec.Found {
		task.CheckSpecCoverage(task.CoverageIn{SpecIDs: sh.specIDs(sink, spec.Spec), Covered: append(allCovers, task.InlineCovers(text)...), Errors: errs})
	}

	shown := ""
	if tasksDir != "" {
		shown = homeShown(sink, tasksDir)
	}
	for _, d := range unlisted.Dirs() {
		errs.Unproven = append(errs.Unproven, d+" could not be listed, so a file a Tests row names by its basename was not looked for there")
	}
	out := report.Render(report.RenderIn{Findings: errs, AdrShown: homeShown(sink, adr), TasksShown: shown, Identity: sh.identity(), Withdrawn: withdrawn})
	report.Print(report.PrintIn{Env: sink, Lines: out.Lines})
	sink.code = out.Exit
	key := adrName
	if root != "" {
		if rel, ok := sh.relToRoot(sink, root, adr); ok {
			key = rel
		}
	}
	return &survive{Start: parent, Key: key, Advice: errs.Advice, Want: want, TaskReadError: taskReadError}
}

func anyNonReadme(env corpus.Env, dir string) (bool, error) {
	ls, err := env.ListDir(corpus.ListDirIn{Path: dir})
	if err != nil {
		return false, err
	}
	for _, e := range ls.Entries {
		if isMD(e.Name) && strings.ToLower(e.Name) != "readme.md" {
			return true, nil
		}
	}
	return false, nil
}

// directoryBranch is the "expected a record FILE, got a directory" answer (7019-7062); it always exits 1.
func (sh *shared) directoryBranch(sink *sinkEnv, adr string) {
	sibling := withSuffix(adr, ".md")
	if !exists(sink, sibling) {
		if mine, ok := siblingNumber(pyName(adr)); ok {
			for _, cand := range globMD(sink, pyParent(adr)) {
				if theirs, ok := siblingNumber(cand); ok && theirs == mine {
					sibling = pyJoin(pyParent(adr), cand)
					break
				}
			}
		}
	}
	var records []string
	for _, n := range globMD(sink, adr) {
		if strings.ToLower(n) != "readme.md" {
			records = append(records, pyJoin(adr, n))
		}
	}
	sort.Strings(records)
	sink.print("expected a record FILE, got a directory: " + oneLine(homeShown(sink, adr)))
	switch {
	case exists(sink, sibling):
		sink.print("  the record for this directory is " + oneLine(homeShown(sink, sibling)) + " — lint that, and this directory's tasks are found beside it")
	case len(records) > 0:
		sink.print("  this directory holds records; lint one of them:")
		for i, f := range records {
			if i == 5 {
				sink.print(fmt.Sprintf("    (+%d more)", len(records)-5))
				break
			}
			sink.print("    " + oneLine(homeShown(sink, f)))
		}
	default:
		sink.print("  and it holds no .md record to lint")
	}
	sink.print("  there is no whole-corpus mode; `adr-debt <corpus-dir>` is the tool that reads a directory")
	exit(1)
}

// noTasksAdvice is the `tasks_dir is None` arm (7157-7213). TODO record: the pending-status advice needs implementation_paths.
func (sh *shared) noTasksAdvice(errs *report.Findings, world checksio.World, adrName, text string) {
	if inlineTasks.MatchString(text) {
		errs.Advise(adrName + ": its tasks are written inline, as `### T<n>` sections. This gate reads task files only, so those tasks, their Depends-on/Produces/Consumes edges and the Inter-task Contracts rows were NOT checked. Move the tasks to task files for adr-lint, adr-next and adr-verify to read them.")
	}
	n := 0
	for _, ln := range textx.Splitlines(textx.SplitlinesIn{Text: text}).Lines {
		if hasTaskRef(ln) && hasDone(ln) {
			n++
		}
	}
	if n > 0 {
		errs.Advise(fmt.Sprintf("%s: %d inline task(s) marked done, and no tasks/ directory — nothing here can carry tool-written evidence, so adr-verify has nowhere to write and adr-lint cannot check the claim. Move them to task files.", adrName, n))
	}
	// Without tasks nothing reads a pending Status against evidence: the one observation this gate can make is whether
	// every path the record's ## Implementation names is known to git (adr-lint 7229-7249).
	statusText := rows.RecordStatus(rows.StatusIn{Text: text}).Value
	if rows.StatusKind(rows.WordIn{Value: statusText}).Kind != "pending" {
		return
	}
	named := adrcheck.ImplementationPaths(adrcheck.ImplementationPathsIn{Text: text}).Paths
	if len(named) == 0 {
		return
	}
	tracked := world.Corpus.Tracked()
	if !tracked.OK {
		errs.Advise(fmt.Sprintf("%s: Status is `%s` and no tasks/ directory carries evidence, so nothing here checks that status — and git could not be asked whether the paths ## Implementation names exist, so that check did NOT run", adrName, statusText))
		return
	}
	for _, p := range named {
		if _, ok := tracked.Set[p]; ok {
			continue
		}
		held := false
		for _, t := range tracked.Paths {
			if strings.HasPrefix(t, p+"/") {
				held = true
				break
			}
		}
		if !held {
			return
		}
	}
	errs.Advise(fmt.Sprintf("%s: Status is `%s` and no tasks/ directory carries evidence, so NOTHING here checks that status against what was built. Every path its ## Implementation names (%d) already exists in this repository. That is consistent with a decision carried out and never re-labelled, and with a plan naming files that predate it — this gate cannot tell which. If it was executed, say so in Status", adrName, statusText, len(named)))
}

// hasTaskRef is re.search(r"(?<!\w)T\d+(?!\w)", line).
func hasTaskRef(line string) bool {
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		if rs[i] != 'T' || (i > 0 && textx.IsWord(rs[i-1])) {
			continue
		}
		j := i + 1
		for j < len(rs) && rs[j] >= '0' && rs[j] <= '9' {
			j++
		}
		if j > i+1 && (j == len(rs) || !textx.IsWord(rs[j])) {
			return true
		}
		// \d+ may give back digits, but then (?!\w) sees a digit: no match from a shorter run.
	}
	return false
}

// hasDone is re.search(r"\bdone\b", line, re.I).
func hasDone(line string) bool {
	for _, loc := range doneWord.FindAllStringIndex(line, -1) {
		before, after := []rune(line[:loc[0]]), []rune(line[loc[1]:])
		if (len(before) == 0 || !textx.IsWord(before[len(before)-1])) && (len(after) == 0 || !textx.IsWord(after[0])) {
			return true
		}
	}
	return false
}

var terminalWords = map[string]bool{"withdrawn": true, "superseded": true, "abandoned": true, "cancelled": true, "canceled": true}
var terminalLine = regexp.MustCompile(`(?m)^\*{0,2}Status:?\*{0,2}[ \t]*:?[ \t]*(.+)$`)

// terminalStatus is terminal_task_status (2513).
func terminalStatus(text string) string {
	m := terminalLine.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	value := strings.ToLower(strings.Trim(textx.Strip(textx.StripIn{Text: m[1]}).Text, "`*"))
	words := strings.Fields(value)
	first := ""
	if len(words) > 0 {
		first = strings.Trim(strings.Trim(words[0], ".,;:"), "`*")
	}
	if terminalWords[value] || terminalWords[first] {
		return value
	}
	return ""
}

// taskIndexPath is task_index_path (6947).
func taskIndexPath(env corpus.Env, dir string) string {
	readme := pyJoin(dir, "README.md")
	if exists(env, readme) {
		return readme
	}
	if ls, err := env.ListDir(corpus.ListDirIn{Path: dir}); err == nil {
		for _, e := range ls.Entries {
			if strings.ToLower(e.Name) == "readme.md" {
				return pyJoin(dir, e.Name)
			}
		}
	}
	return readme
}

// recordWideChecks is steps 24 (7321-7330): the checks every record gets. The three that read the corpus run
// concurrently, each in its own Fork, and merge in Python's order.
func (sh *shared) recordWideChecks(sink *sinkEnv, errs *report.Findings, world checksio.World, inTree bool, corpusDir, adrName, text string) {
	if world.Root != "" && (world.Corpus == nil || !inTree) {
		f := checks.CheckLookalikeNames(checks.LookalikeIn{Names: []string{adrName}})
		addChecks(errs, f.Blocking, f.Advice)
		return
	}
	recs := sh.recordIndex(world, corpusDir)
	var ptr, cyc *report.Findings
	var dup checks.Findings
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		ptr = checksio.CheckPointers(checksio.PointersIn{World: world, Records: recs, CorpusDir: corpusDir, Name: adrName, Text: text, Errors: errs.Fork()}).Findings
	}()
	go func() {
		defer wg.Done()
		cyc = sh.cycles(world, recs, corpusDir, errs)
	}()
	go func() {
		defer wg.Done()
		files := recs.RecordFiles(checksio.RecordFilesIn{CorpusDir: corpusDir})
		var nums []checks.RecordNumber
		for _, r := range files.Files {
			nums = append(nums, checks.RecordNumber{Name: r.Name, Number: fmt.Sprint(r.Number)})
		}
		dup = checks.CheckDuplicateNumber(checks.DuplicateNumberIn{Name: adrName, Records: nums, Listed: files.OK})
	}()
	wg.Wait()
	// check_enforcement runs before pointers in Python; its advice leads.
	enf := checksio.CheckEnforcement(checksio.EnforcementIn{World: world, Lookup: checksio.GoTestLookup{World: world}, Name: adrName, Text: text, GateDir: gateDir(sink), Errors: errs.Fork()}).Findings
	errs.Merge(enf)
	errs.Merge(ptr)
	errs.Merge(cyc)
	addChecks(errs, dup.Blocking, dup.Advice)
	f := checks.CheckLookalikeNames(checks.LookalikeIn{Names: []string{adrName}})
	addChecks(errs, f.Blocking, f.Advice)
}
