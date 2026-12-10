package next

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/recordfs"
)

// load (adr-next 905-1114): one tasks directory read into its tasks, each a dict whose keys keep Python's order.

// The two dict shapes: load's own, and unreadable_task's (duplicate_task updates it in place, so its order stays).
const (
	shapeLoad = iota
	shapeUnreadable
)

// Info is one task's dict. A nil pointer is Python's None.
type Info struct {
	shape                         int
	ID, Path, Goal                string
	DependsOn, Consumes, Produces string
	Acceptance                    *string
	HumanObserved, Done           bool
	Unproven                      *string
	UnsignedHumanProof            []string
	StoppedBy                     *string
	Foreign                       bool
	TerminalStop                  *string
	BlockedOn                     *string
	Unreadable                    bool
	Duplicate                     []string // nil is None
	BlockedBy                     []string // set by classify for a blocked task (appended last)
	hasBlockedBy                  bool
	pending                       bool // a placeholder load left for settle: ID and Path only
}

// bom is U+FEFF, which text.lstrip(chr(0xFEFF)) removes.
var bom = string(rune(0xfeff))

func ptr(s string) *string { return &s }

func opt(s string, ok bool) *string {
	if !ok {
		return nil
	}
	return &s
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// taskSet is the infos dict: insertion order kept, a reassigned id keeps its place.
type taskSet struct {
	order   []string
	m       map[string]Info
	pending []pendingTask // the task files whose dict settle builds
	absent  *absentAsk    // the git listing loadAbsent reads, asked while the next directories are read
}

// absentAsk is one `git ls-files` loadDeferred started and finishAbsent reads.
type absentAsk struct {
	dir  string
	done chan struct{}
	out  corpus.GitOut
	err  error
}

// pendingTask is one read task file whose dict (r.task) is not built yet: everything r.task reads.
type pendingTask struct {
	tid, path, text, root string
	owner                 int
	hasOwner              bool
}

func newTaskSet() *taskSet { return &taskSet{m: map[string]Info{}} }

func (s *taskSet) set(id string, inf Info) {
	if _, ok := s.m[id]; !ok {
		s.order = append(s.order, id)
	}
	s.m[id] = inf
}

func (s *taskSet) has(id string) bool { _, ok := s.m[id]; return ok }
func (s *taskSet) len() int           { return len(s.order) }
func homeShown(env corpus.Env, p string) string {
	return recordfs.HomeShown(recordfs.HomeShownIn{Env: env, Path: p}).Text
}

func osReason(err error) string { return recordfs.OSReason(recordfs.OSReasonIn{Err: err}).Text }

func (r *run) gitRoot(dir string) string {
	return recordfs.GitRoot(recordfs.GitRootIn{Env: r.env, Dir: dir}).Root
}

func (r *run) stat(p string) (corpus.StatOut, bool) {
	st, err := r.env.Stat(corpus.StatIn{Path: p})
	return st, err == nil
}

func (r *run) isDir(p string) bool  { st, ok := r.stat(p); return ok && st.IsDir }
func (r *run) isFile(p string) bool { st, ok := r.stat(p); return ok && st.IsRegular }
func (r *run) exists(p string) bool { _, ok := r.stat(p); return ok }

// glob is Path.glob("*.md"): the names ending `.md` (case as written), sorted by name; a listing that fails is empty.
func (r *run) glob(dir string) []string {
	list, err := r.env.ListDir(corpus.ListDirIn{Path: dir})
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range list.Entries {
		if strings.HasSuffix(e.Name, ".md") {
			out = append(out, e.Name)
		}
	}
	return out
}

// readNamed is read_named: the text as read_text(errors="replace") reads it, or could-not-run at exit 1.
func (r *run) readNamed(p string) string {
	data, err := r.env.ReadFile(corpus.ReadFileIn{Path: p})
	if err != nil {
		r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", r.homeShown(p), osReason(err)))
		r.exit(1)
	}
	return universalNewlines(corpus.DecodeReplace(data.Data))
}

// declaredID is declared_id: the title's id, else the first T<n> in the name, upper-cased; "" for None.
func declaredID(name, text string) string {
	if m := taskTitleID.MatchAt(SearchIn{Text: text}); m.Found {
		return pyUpper(m.Group(1))
	}
	if m := tidRE.Search(SearchIn{Text: name}); m.Found {
		return pyUpper(m.Group(0))
	}
	return ""
}

// foreignStop is foreign_stop: the task's title names another record than the directory's owner.
func foreignStop(text string, owner int, hasOwner bool) (string, bool) {
	m := taskRecord.MatchAt(SearchIn{Text: strings.TrimLeft(text, bom)})
	if !hasOwner || !m.Found {
		return "", false
	}
	named := pyInt(m.Group(1))
	if named == owner {
		return "", false
	}
	return fmt.Sprintf("its title names ADR-%03d, not ADR-%03d, whose tasks directory it was read from (a link, or a copy) — prove it from ADR-%03d's own tasks", named, owner, named), true
}

// unreadableTask is unreadable_task.
func unreadableTask(tid, path, why string) Info {
	return Info{shape: shapeUnreadable, ID: tid, Path: path, Goal: tid, StoppedBy: ptr(why), Unreadable: true, UnsignedHumanProof: []string{}}
}

// duplicateTask is duplicate_task: stopped, every file declaring the id in Duplicate.
func duplicateTask(held Info, path, why string, unreadable bool) Info {
	files := map[string]bool{path: true}
	if len(held.Duplicate) > 0 {
		for _, f := range held.Duplicate {
			files[f] = true
		}
	} else {
		files[held.Path] = true
	}
	entry := unreadableTask(held.ID, path, why)
	entry.Duplicate = make([]string, 0, len(files))
	for f := range files {
		entry.Duplicate = append(entry.Duplicate, f)
	}
	sort.Strings(entry.Duplicate)
	entry.Unreadable = unreadable || held.Unreadable
	return entry
}

// tidOf is TID_RE.search(name.upper()): the id a file name carries, "" for none.
func tidOf(name string) string {
	if m := tidRE.Search(SearchIn{Text: pyUpper(name)}); m.Found {
		return m.Group(0)
	}
	return ""
}

// load is load(tasksDir): the directory read and every task's dict built.
func (r *run) load(tasksDir string) *taskSet {
	set := r.loadDeferred(tasksDir)
	r.finishAbsent(set)
	r.settle([]*taskSet{set}, false)
	return set
}

// loadDeferred is load without building the dicts of the task files it read: each holds a placeholder (its ID and
// Path, all that load's own duplicate and odd-name rules read of it) until settle builds it. What it prints, and
// where it exits, is load's: building a dict prints nothing.
func (r *run) loadDeferred(tasksDir string) *taskSet {
	set := newTaskSet()
	root := r.gitRoot(tasksDir)
	abs, _ := filepath.Abs(tasksDir)
	owner, hasOwner := recordNumber(pyName(pyParent(abs)), false)

	list, err := r.env.ListDir(corpus.ListDirIn{Path: tasksDir})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", r.homeShown(tasksDir), osReason(err)))
		r.exit(1)
	}
	for _, e := range list.Entries {
		lower := pyLower(e.Name)
		if !strings.HasSuffix(lower, ".md") || lower == "readme.md" {
			continue
		}
		path := pyJoin(tasksDir, e.Name)
		if !r.isFile(path) {
			if id := tidOf(e.Name); id != "" && set.has(id) {
				set.set(id, duplicateTask(set.m[id], path, fmt.Sprintf("could not tell which file is %s: %s and %s both declare it, and %s is not a regular file, so its state is UNPROVEN",
					id, pyName(set.m[id].Path), e.Name, e.Name), true))
			} else if id != "" {
				set.set(id, unreadableTask(id, path, fmt.Sprintf("could not read it: %s is not a regular file (a FIFO, a directory or a device), so it was not opened and its state is UNPROVEN", e.Name)))
			}
			continue
		}
		text := r.readNamed(path)
		unreadable := ""
		if strings.Contains(text, "\x00") {
			unreadable = "holds NUL bytes (saved as UTF-16, or binary?)"
		} else if pyStrip(text) == "" {
			unreadable = "is empty"
		}
		if unreadable != "" {
			if id := tidOf(e.Name); id != "" && set.has(id) {
				set.set(id, duplicateTask(set.m[id], path, fmt.Sprintf("could not tell which file is %s: %s and %s both declare it, and %s %s, so its state is UNPROVEN",
					id, pyName(set.m[id].Path), e.Name, e.Name, unreadable), true))
			} else if id != "" {
				set.set(id, unreadableTask(id, path, fmt.Sprintf("could not read it: %s %s, so its state is UNPROVEN", e.Name, unreadable)))
			}
			continue
		}
		tid := declaredID(e.Name, text)
		if tid == "" {
			continue
		}
		if held, ok := set.m[tid]; ok && held.Path != path {
			set.set(tid, duplicateTask(held, path, fmt.Sprintf("could not tell which file is %s: %s and %s both declare it, so its state is UNPROVEN; give one of them its own id",
				tid, pyName(held.Path), e.Name), false))
			continue
		}
		set.set(tid, Info{shape: shapeLoad, ID: tid, Path: path, pending: true})
		set.pending = append(set.pending, pendingTask{tid, path, text, root, owner, hasOwner})
	}
	r.loadOddNames(tasksDir, set)
	set.absent = r.startAbsent(tasksDir)
	return set
}

// settle builds the dict of every placeholder still standing in these sets, on at most NumCPU workers. Each dict is
// a function of its own file and the repository (r.task prints nothing and never exits), so the order they are built
// in changes no answer; each lands in its own slot, and the sets are written afterwards by this goroutine alone, in
// load's order. A placeholder a later file replaced (a duplicate, an odd name) is not built. keep says whether the
// lock reader's answers are kept in adr.index (lockindex.go): a corpus query, whose many tasks pay for opening and
// checking the index; one record's query costs less than that and computes them.
func (r *run) settle(sets []*taskSet, keep bool) {
	type job struct {
		set *taskSet
		p   pendingTask
	}
	var jobs []job
	for _, s := range sets {
		for _, p := range s.pending {
			if cur, ok := s.m[p.tid]; ok && cur.pending && cur.Path == p.path {
				jobs = append(jobs, job{s, p})
			}
		}
		s.pending = nil
	}
	pend := make([]pendingTask, len(jobs))
	for i, j := range jobs {
		pend[i] = j.p
	}
	if keep {
		r.openLocks(pend)
	}
	infos := make([]Info, len(jobs))
	var crash any
	var once sync.Once
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < min(runtime.NumCPU(), len(jobs)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if p := recover(); p != nil {
					once.Do(func() { crash = p })
					for range next {
					}
				}
			}()
			for i := range next {
				p := jobs[i].p
				infos[i] = r.task(p.tid, p.path, p.text, p.root, p.owner, p.hasOwner)
			}
		}()
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	wg.Wait()
	if crash != nil {
		panic(crash) // in the query's own goroutine, where query recovers it
	}
	for i, j := range jobs {
		j.set.m[j.p.tid] = infos[i]
	}
	r.saveLocks()
}

// task is the dict load builds for a task file it read.
func (r *run) task(tid, path, text, root string, owner int, hasOwner bool) Info {
	a := acceptance(text)
	human := a.human()
	conflicted := grammar.ConflictMarkers(grammar.ConflictMarkersIn{Text: text}).Lines
	_, foreign := foreignStop(text, owner, hasOwner)
	done := len(conflicted) == 0 && !foreign
	if done {
		_, stop := r.humanStop(text, root)
		done = !stop && r.isDone(path, text, a, root)
	}
	inf := Info{shape: shapeLoad, ID: tid, Path: path, HumanObserved: human, Done: done, Foreign: foreign}
	first := strings.SplitN(strings.TrimLeft(text, bom), "\n", 2)[0]
	inf.Goal = pyStrip(goalHash.ReplaceAllString(first, ""))
	inf.DependsOn, inf.Consumes, inf.Produces = headerVal(text, "Depends-on"), headerVal(text, "Consumes"), headerVal(text, "Produces")
	if !human {
		inf.Acceptance = opt(a.first, a.hasFirst)
	}
	if !done {
		if note, ok := unreadableNote(text); ok {
			inf.Unproven = ptr(note)
		} else {
			inf.Unproven = opt(r.unprovableEvidence(path, text, a, root))
		}
		inf.UnsignedHumanProof = []string{}
	} else {
		inf.UnsignedHumanProof = checksio.UnsignedHumanProofSteps(checksio.UnsignedStepsIn{Text: text}).Steps
		if inf.UnsignedHumanProof == nil {
			inf.UnsignedHumanProof = []string{}
		}
	}
	for _, stop := range []func() (string, bool){
		func() (string, bool) { return foreignStop(text, owner, hasOwner) },
		func() (string, bool) { return conflictStop(conflicted) },
		func() (string, bool) { return r.humanStop(text, root) },
		func() (string, bool) { return statusStop(text) },
		func() (string, bool) { return acceptanceStop(text) },
	} {
		if why, ok := stop(); ok {
			inf.StoppedBy = ptr(why)
			break
		}
	}
	inf.TerminalStop = opt(terminalStop(text))
	if b := headerVal(text, "Blocked-on"); b != "" {
		inf.BlockedOn = ptr(b)
	}
	return inf
}

// loadOddNames stops a file named like a task with whitespace or a dot after `.md`.
func (r *run) loadOddNames(tasksDir string, set *taskSet) {
	list, err := r.env.ListDir(corpus.ListDirIn{Path: tasksDir})
	if err != nil {
		return
	}
	for _, e := range list.Entries {
		bare := pastMD(e.Name)
		if bare == e.Name || !strings.HasSuffix(pyLower(bare), ".md") {
			continue
		}
		tid := tidOf(bare)
		if tid == "" {
			continue
		}
		also := ""
		if held, ok := set.m[tid]; ok {
			also = fmt.Sprintf("; %s names %s too", pyName(held.Path), tid)
		}
		tail := "a dot"
		if pyStrip(e.Name[len(bare):]) == "" {
			tail = "whitespace"
		}
		set.set(tid, unreadableTask(tid, pyJoin(tasksDir, e.Name), fmt.Sprintf("could not read it: the file name %s ends in %s after .md, so it is not read as a task file and its state is UNPROVEN%s", bare, tail, also)))
	}
}

// startAbsent asks git, on a goroutine of its own, what loadAbsent reads: the files git lists in tasksDir. Git's
// answer does not depend on when it is asked within one query, and loadAbsent prints nothing, so a corpus query
// reads the next records' directories while git answers.
func (r *run) startAbsent(tasksDir string) *absentAsk {
	a := &absentAsk{dir: tasksDir, done: make(chan struct{})}
	go func() {
		defer close(a.done)
		a.out, a.err = r.env.Git(corpus.GitIn{Dir: tasksDir, Args: []string{"ls-files", "-z", "--", "."}})
	}()
	return a
}

// finishAbsent is load's last step, loadAbsent, once its git answer is in.
func (r *run) finishAbsent(set *taskSet) {
	a := set.absent
	if a == nil {
		return
	}
	set.absent = nil
	<-a.done
	r.loadAbsent(a.dir, set, a.out, a.err)
}

// loadAbsent stops a task git lists here and the disk does not hold (listed_absent).
func (r *run) loadAbsent(tasksDir string, set *taskSet, out corpus.GitOut, err error) {
	if err != nil || out.Code != 0 {
		return
	}
	var names []string
	for _, name := range strings.Split(out.Stdout, "\x00") {
		if name == "" || strings.Contains(name, "/") || !strings.HasSuffix(pyLower(pastMD(name)), ".md") ||
			pyLower(name) == "readme.md" || r.exists(pyJoin(tasksDir, name)) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		tid := tidOf(name)
		if tid == "" || set.has(tid) {
			continue
		}
		set.set(tid, unreadableTask(tid, pyJoin(tasksDir, name), fmt.Sprintf("could not read it: git lists %s here but the disk does not hold it, so its state is UNPROVEN", name)))
	}
}

// CompletionIn names a task the writer is about to mark complete.
type CompletionIn struct {
	Env                  corpus.Env
	Root, Path, ID, Text string
	Owner                int
}

// CompletionProblem applies the same proof, ownership and stop checks as a readiness query.
func CompletionProblem(in CompletionIn) string {
	info := newRun(in.Env, "").task(in.ID, in.Path, in.Text, in.Root, in.Owner, true)
	if info.StoppedBy != nil {
		return *info.StoppedBy
	}
	if info.Unproven != nil {
		return *info.Unproven
	}
	if !info.Done {
		return "adr-next could not verify completion against the current Acceptance and test lock"
	}
	return ""
}
