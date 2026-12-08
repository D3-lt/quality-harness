package main

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"

	"adrlint/checks"
	checksio "adrlint/checks/io"
	"adrlint/checks/task"
	"adrlint/corpus"
	"adrlint/report"
)

// tasksIn is everything the tasks branch of one record reads.
type tasksIn struct {
	sink     *sinkEnv
	errs     *report.Findings
	world    checksio.World
	root     string
	tasksDir string
	adrName  string
	adrText  string
	adrRel   string // the record's repository-relative path, "" outside the root
}

type keyedInfo struct {
	key  string
	info *task.Info
}

// tasksBranch is `if tasks_dir:` (adr-lint 7210-7319). Each task file is one concurrent check (a Fork of the
// collector, merged in task order); the checks that read all of them run after.
func (sh *shared) tasksBranch(in tasksIn) (withdrawn []report.Withdrawn, covers []string) {
	sink, errs := in.sink, in.errs
	tasksDir := in.tasksDir
	var files []string
	for _, n := range globMD(sink, tasksDir) {
		if strings.ToLower(n) != "readme.md" {
			files = append(files, n)
		}
	}
	for _, n := range files { // refuse_irregular over every task file first, in order, as Python does
		sh.refuseIrregular(sink, pyJoin(tasksDir, n))
	}
	texts := make([]string, len(files))
	errsRead := make([]error, len(files))
	var wg sync.WaitGroup
	for k := range files {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := sink.ReadFile(corpus.ReadFileIn{Path: pyJoin(tasksDir, files[k])})
			texts[k], errsRead[k] = readNamed(r.Data), err
		}()
	}
	wg.Wait()
	for k, err := range errsRead {
		if err != nil {
			sh.couldNotRun(sink, sh.shownByRealPath(sink, pyJoin(tasksDir, files[k])), err)
		}
	}
	var stems []string
	for k, name := range files {
		stem := pyStem(name)
		if _, ok := searchStemTaskID(stem); ok {
			stems = append(stems, stem)
		} else if key := taskKey(stem, texts[k]); key != "" {
			stems = append(stems, key)
		} else {
			stems = append(stems, stem)
		}
		if t := terminalStatus(texts[k]); t != "" {
			withdrawn = append(withdrawn, report.Withdrawn{Name: name, Status: t})
		}
	}
	f := checks.CheckLookalikeNames(checks.LookalikeIn{Names: files})
	addChecks(errs, f.Blocking, f.Advice)
	if len(files) == 0 {
		var nested []string
		if ls, err := sink.ListDir(corpus.ListDirIn{Path: tasksDir}); err == nil {
			for _, e := range ls.Entries {
				if e.IsDir && anyNonReadme(sink, pyJoin(tasksDir, e.Name)) {
					nested = append(nested, e.Name)
				}
			}
		}
		if len(nested) > 0 {
			var names []string
			for _, n := range nested {
				names = append(names, n+"/")
			}
			verb := " hold"
			if len(nested) == 1 {
				verb = " holds"
			}
			errs.Append(tasksDir + ": no task files directly in it — " + strings.Join(names, ", ") + verb + " task files, which this gate has not entered; name this record's own as the second argument (`adr-lint <record> <tasks dir>`)")
		} else {
			errs.Append(tasksDir + ": no task files")
		}
	}
	var named []task.NamedText
	for k, name := range files {
		named = append(named, task.NamedText{Name: name, Text: texts[k]})
	}
	task.CheckReachability(named, errs)

	// The record directory of a task is three levels up from its file: the tasks dir's parent's parent.
	corpusDir, haveCorpus := "", false
	if in.root != "" {
		corpusDir, haveCorpus = sh.relToRoot(sink, in.root, pyParent(pyParent(tasksDir)))
	}
	recs := sh.recordIndex(in.world, corpusDir)
	type run struct {
		errs *report.Findings
		out  task.CheckOut
	}
	runs := make([]run, len(files))
	for k := range files {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel := ""
			if in.root != "" {
				rel, _ = sh.relToRoot(sink, in.root, pyJoin(tasksDir, files[k]))
			}
			fork := errs.Fork()
			runs[k] = run{fork, task.CheckTask(task.CheckIn{World: in.world, Records: recs, Shell: realShell{}, Name: files[k], Rel: rel,
				CorpusDir: corpusDir, HasCorpusDir: haveCorpus, Text: texts[k], AllStems: stems, Errors: fork})}
		}()
	}
	wg.Wait()

	var infos []keyedInfo
	index := map[string]int{}
	var declaredOrder []string
	declared := map[string][]string{}
	said := map[[3]string]bool{}
	seenCovers := map[string]bool{}
	for k, name := range files {
		errs.Merge(runs[k].errs)
		for _, c := range runs[k].out.Covers {
			if !seenCovers[c] {
				seenCovers[c] = true
				covers = append(covers, c)
			}
		}
		info := runs[k].out.Info
		if info == nil {
			continue
		}
		stem := pyStem(name)
		tid, own := stemTaskIDOf(stem), taskID(stem, texts[k])
		if tid != "" && own != tid {
			errs.AppendEvidence(fmt.Sprintf("%s: its title declares %s and its file name %s; give the file one id", name, own, tid))
		}
		if own != "" {
			if _, ok := declared[own]; !ok {
				declaredOrder = append(declaredOrder, own)
			}
			declared[own] = append(declared[own], name)
		}
		key := tid
		if key == "" {
			key = own
		}
		if key != "" {
			if at, ok := index[key]; ok {
				said[[3]string{key, infos[at].info.Name, name}] = true
				errs.AppendEvidence(fmt.Sprintf("could not tell which file is %s: %s and %s both declare it; give one of them its own id", key, infos[at].info.Name, name))
				continue
			}
			index[key] = len(infos)
			infos = append(infos, keyedInfo{key, info})
		}
	}
	for _, own := range declaredOrder {
		fs := declared[own]
		for _, later := range fs[1:] {
			if !said[[3]string{own, fs[0], later}] {
				said[[3]string{own, fs[0], later}] = true
				errs.AppendEvidence(fmt.Sprintf("could not tell which file is %s: %s and %s both declare it; give one of them its own id", own, fs[0], later))
			}
		}
	}

	readmeText := ""
	readme := taskIndexPath(sink, tasksDir)
	if exists(sink, readme) {
		readmeText = readNamed(sh.readRegular(sink, readme, true))
		f := checks.CheckReadme(checks.ReadmeIn{Text: readmeText, Stems: stems})
		addChecks(errs, f.Blocking, f.Advice)
		task.CheckReadmeRowWidths(readmeText, errs)
	} else {
		errs.Advise(tasksDir + ": no README.md index")
	}
	var plain []checks.Task
	var ioTasks []checksio.Task
	for _, ki := range infos {
		plain = append(plain, ki.info.Plain(ki.key))
		ioTasks = append(ioTasks, ki.info.IO(ki.key))
	}
	d := checks.CheckDag(checks.DagIn{Tasks: plain, ReadmeText: readmeText})
	addChecks(errs, d.Blocking, d.Advice)
	task.CheckGoAcceptanceFences(task.GoFencesIn{World: in.world, Tasks: ioTasks, Errors: errs})
	if done := checksio.ClaimedDoneIDs(checksio.ClaimedDoneIn{Readme: readmeText, Tasks: ioTasks}); len(done) > 0 {
		text, ok := sh.trackedText(in.world)
		task.CheckProducedSymbols(task.ProducedIn{Tasks: ioTasks, Readme: readmeText, Tracked: text, HasTracked: ok, Errors: errs})
	}
	lookup := checksio.GoTestLookup{World: in.world}
	errs.Protected(func() {
		checksio.CheckVerification(checksio.VerificationIn{World: in.world, Tasks: ioTasks, Readme: readmeText, Errors: errs})
		checksio.CheckReceipts(checksio.ReceiptsIn{World: in.world, Tasks: ioTasks, Errors: errs})
		checksio.CheckTestLock(checksio.TestLockIn{World: in.world, Lookup: lookup, Tasks: ioTasks, Readme: readmeText, Record: in.adrRel, Errors: errs})
		v := checks.CheckTaskStatusVocabulary(checks.StatusVocabIn{ReadmeText: readmeText, Tasks: plain})
		addChecks(errs, v.Blocking, v.Advice)
		task.CheckStatusAllowsExecution(task.StatusIn{Name: in.adrName, Text: in.adrText, Readme: readmeText, Tasks: ioTasks, Errors: errs})
		checksio.CheckTestsExist(checksio.TestsExistIn{World: in.world, Lookup: lookup, Tasks: ioTasks, Readme: readmeText, Record: in.adrRel, Errors: errs, RefuseSpecial: func(p string) { sh.refuseSpecial(in.sink, p) }})
		checksio.CheckTestsCanFail(checksio.TestsCanFailIn{World: in.world, Tasks: ioTasks, Readme: readmeText, Record: in.adrRel, Errors: errs})
		checksio.CheckMutationEvidence(checksio.MutationIn{Tasks: ioTasks, Readme: readmeText, Errors: errs})
		checksio.CheckNamedTestsAreRun(checksio.NamedTestsRunIn{Tasks: ioTasks, Readme: readmeText, Errors: errs})
	})
	c := checks.CheckFileCollisions(checks.FileCollisionsIn{Tasks: plain})
	addChecks(errs, c.Blocking, c.Advice)
	t := checks.CheckContractTable(checks.ContractIn{Name: in.adrName, Text: in.adrText, Stems: stems})
	addChecks(errs, t.Blocking, t.Advice)
	return withdrawn, covers
}

// trackedText is tracked_text(root, tracked), read once per corpus root for the whole run.
func (sh *shared) trackedText(w checksio.World) (string, bool) {
	sh.mu.Lock()
	e := sh.texts[w.Root]
	if e == nil {
		e = &textEntry{}
		sh.texts[w.Root] = e
	}
	sh.mu.Unlock()
	e.once.Do(func() { e.text, e.ok = task.TrackedText(w) })
	return e.text, e.ok
}

type textEntry struct {
	once sync.Once
	text string
	ok   bool
}

// gateDir is the directory the gate's own scripts live in (plugin/bin): where `Enforced-by` finds a gate.
func gateDir(env corpus.Env) string {
	if o := env.Getenv(corpus.GetenvIn{Name: "ADR_LINT_PLUGIN_ROOT"}); o.Set && o.Value != "" {
		return path.Join(o.Value, "bin")
	}
	return exeDir()
}

// lockDrift is report_lock_drift (adr-lint 6954): the owner's done claims, the lock findings of the one changed test
// file grouped as the full check groups them.
func (sh *shared) lockDrift(sink *sinkEnv, world checksio.World, adr, tasksDir, changed string) {
	if !isDir(sink, tasksDir) {
		sink.eprint("[adr-lint] could not run: missing tasks directory " + oneLine(tasksDir))
		exit(2)
	}
	readme := ""
	if index := taskIndexPath(sink, tasksDir); exists(sink, index) {
		sh.refuseIrregular(sink, index)
		r, err := sink.ReadFile(corpus.ReadFileIn{Path: index})
		if err != nil {
			sh.couldNotRun(sink, index, err)
		}
		readme = readNamed(r.Data)
	}
	var infos []checksio.Task
	seen := map[string]bool{}
	files := globMD(sink, tasksDir)
	sort.Strings(files)
	for _, n := range files {
		if strings.ToLower(n) == "readme.md" {
			continue
		}
		sh.refuseIrregular(sink, pyJoin(tasksDir, n))
		r, err := sink.ReadFile(corpus.ReadFileIn{Path: pyJoin(tasksDir, n)})
		if err != nil {
			sh.couldNotRun(sink, pyJoin(tasksDir, n), err)
		}
		text := readNamed(r.Data)
		stem := pyStem(n)
		key := stemTaskIDOf(stem)
		if key == "" {
			key = taskID(stem, text)
		}
		if key != "" && !seen[key] && !strings.Contains(text, "\x00") {
			seen[key] = true
			in := task.CheckTask(task.CheckIn{World: world, Name: n, Text: text, Errors: &report.Findings{}})
			if in.Info != nil {
				infos = append(infos, in.Info.IO(key))
			}
		}
	}
	record := ""
	if world.Root != "" {
		if rel, ok := sh.relToRoot(sink, world.Root, adr); ok {
			record = rel
		}
	}
	errs := &report.Findings{}
	checksio.CheckTestLock(checksio.TestLockIn{World: world, Lookup: checksio.GoTestLookup{World: world}, Tasks: infos, Readme: readme, Record: record, OnlyFile: changed, HasOnly: true, Errors: errs})
	failed := false
	for _, group := range []struct {
		prefix   string
		messages []string
	}{{"", errs.Blocking}, {"advice: ", errs.Advice}} {
		var locked []string
		for _, m := range group.messages {
			if strings.Contains(m, "locked test `") {
				locked = append(locked, m)
			}
		}
		for _, line := range report.Group(report.GroupIn{Messages: locked}).Messages {
			sink.print(oneLine(group.prefix + line))
			if group.prefix == "" {
				failed = true
			}
		}
	}
	if failed {
		exit(1)
	}
	exit(0)
}
