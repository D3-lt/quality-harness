package lint

import (
	_ "embed"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/report"
)

//go:embed usage.txt
var usageText string

// shared is the query side: read models built once and only read by the workers. Each field that is built
// lazily is a map of sync.Once entries, so two workers asking for one corpus wait on one build.
type shared struct {
	env       *cachedEnv
	identity  func() string
	shell     realShell
	taskSlots chan struct{}

	mu    sync.Mutex
	corps map[string]*corpus.Corpus
	runs  map[string]*checksio.Run
	recs  map[string]*recEntry
	cycs  map[string]*cycEntry
}

type recEntry struct {
	once sync.Once
	out  checksio.RecordFilesOut
}
type cycEntry struct {
	once sync.Once
	out  *report.Findings
}

func newShared(env corpus.Env) *shared {
	c := newCachedEnv(env)
	return &shared{env: c, taskSlots: make(chan struct{}, runtime.GOMAXPROCS(0)), identity: sync.OnceValue(func() string { return gateIdentity(c) }), corps: map[string]*corpus.Corpus{}, runs: map[string]*checksio.Run{}, recs: map[string]*recEntry{}, cycs: map[string]*cycEntry{}}
}

// corpusFor is the one Corpus per git root: its two ls-files run once for the whole run.
func (sh *shared) corpusFor(root string) *corpus.Corpus {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	c := sh.corps[root]
	if c == nil {
		c = corpus.New(corpus.NewIn{Env: sh.env, Root: root})
		sh.corps[root] = c
	}
	return c
}

// runFor is the one Run per git root: its memos are built once for the whole run, as the Corpus is.
func (sh *shared) runFor(root string) *checksio.Run {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	r := sh.runs[root]
	if r == nil {
		r = checksio.NewRun()
		sh.runs[root] = r
	}
	return r
}

// relToRoot is the repository-relative slash path of p (resolved), or false when it lies outside the root.
func (sh *shared) relToRoot(env corpus.Env, root, p string) (string, bool) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	if r, err := env.Resolve(corpus.ResolveIn{Path: abs}); err == nil {
		abs = r.Path
	} else if r, err := env.Resolve(corpus.ResolveIn{Path: filepath.Dir(abs)}); err == nil {
		abs = filepath.Join(r.Path, filepath.Base(abs))
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	if rel == "." {
		return "", true
	}
	return filepath.ToSlash(rel), true
}

// recordIndex is the record index read model (concurrency.md row 6): the Records port of checks/io.
type recordIndex struct {
	sh    *shared
	world checksio.World
}

func (sh *shared) recordIndex(w checksio.World, _ string) recordIndex { return recordIndex{sh, w} }

var recordNameNumber = regexp.MustCompile(`(?i)^(?:adr[-_]?)?([0-9]{1,4})[-._]`)

// RecordFiles is record_files (adr-lint 4670): built once per corpus directory, one read per .md in parallel.
// TODO record: _corpus_record_number's title rules (task-shaped and dated names, ADR-063 ids for unnumbered names) are
// approximated by the name's number for a recognised record.
func (r recordIndex) RecordFiles(in checksio.RecordFilesIn) checksio.RecordFilesOut {
	key := r.world.Root + "\x00" + in.CorpusDir
	r.sh.mu.Lock()
	e := r.sh.recs[key]
	if e == nil {
		e = &recEntry{}
		r.sh.recs[key] = e
	}
	r.sh.mu.Unlock()
	e.once.Do(func() { e.out = r.build(in.CorpusDir) })
	return e.out
}

func (r recordIndex) build(dir string) checksio.RecordFilesOut {
	tracked := r.world.Corpus.Tracked()
	if !tracked.OK {
		return checksio.RecordFilesOut{}
	}
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	var names []string
	for _, p := range tracked.Paths { // git order
		if prefix != "" && !strings.HasPrefix(p, prefix) {
			continue
		}
		name := p[len(prefix):]
		if name == "" || strings.Contains(name, "/") || !strings.HasSuffix(strings.ToLower(name), ".md") || strings.ToLower(name) == "readme.md" {
			continue
		}
		names = append(names, name)
	}
	type slot struct {
		file         checksio.RecordFile
		keep, failed bool
	}
	slots := make([]slot, len(names))
	var wg sync.WaitGroup
	for i := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel := path.Join(dir, names[i])
			data, err := r.world.Env.ReadFile(corpus.ReadFileIn{Path: path.Join(r.world.Root, rel)})
			m := recordNameNumber.FindStringSubmatch(names[i])
			if err != nil {
				if m != nil && !exists(r.world.Env, path.Join(r.world.Root, rel)) {
					n, _ := strconv.Atoi(m[1])
					slots[i] = slot{file: checksio.RecordFile{Name: names[i], Number: n}, keep: true}
					return
				}
				slots[i].failed = true
				return
			}
			rec := recognisedAsRecord(r.world.Env, path.Join(r.world.Root, rel), readNamed(data.Data), r.world.Root)
			if rec.OK && m != nil {
				n, _ := strconv.Atoi(m[1])
				slots[i] = slot{file: checksio.RecordFile{Name: names[i], Number: n}, keep: true}
			}
		}()
	}
	wg.Wait()
	var files []checksio.RecordFile
	for _, s := range slots {
		if s.failed {
			return checksio.RecordFilesOut{}
		}
		if s.keep {
			files = append(files, s.file)
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return checksio.RecordFilesOut{Files: files, OK: true}
}

var (
	archiveLifecycle = regexp.MustCompile(`(?m)^\*\*Lifecycle:\*\* Frozen historical ADR records[ \t\v\f\r]*$`)
	taskShaped       = regexp.MustCompile(`(?i)^(?:adr[-_]?)?[0-9]{1,4}[-._]T[0-9]+(?:[-._]|$)`)
	dateShapedName   = regexp.MustCompile(`^[0-9]{4}[-_.][0-9]{1,2}[-_.]`)
)

// ArchivedNumbers is archived_record_numbers (adr-lint 4745): the numbers of records retired into a sibling
// archive directory of this corpus whose README declares it a frozen archive. Citations only.
func (r recordIndex) ArchivedNumbers(in checksio.RecordFilesIn) checksio.ArchivedOut {
	tracked := r.world.Corpus.Tracked()
	if in.CorpusDir == "" || !tracked.OK {
		return checksio.ArchivedOut{}
	}
	parent := ""
	if i := strings.LastIndex(in.CorpusDir, "/"); i >= 0 {
		parent = in.CorpusDir[:i+1]
	}
	prefix := in.CorpusDir + "/"
	siblings := map[string][]string{}
	var order []string
	for _, e := range tracked.Paths {
		if !strings.HasPrefix(e, parent) || strings.HasPrefix(e, prefix) {
			continue
		}
		dir, name, found := strings.Cut(e[len(parent):], "/")
		if found && !strings.Contains(name, "/") {
			if _, seen := siblings[dir]; !seen {
				order = append(order, dir)
			}
			siblings[dir] = append(siblings[dir], name)
		}
	}
	var out checksio.ArchivedOut
	for _, dir := range order {
		names := siblings[dir]
		hasReadme := false
		for _, n := range names {
			hasReadme = hasReadme || n == "README.md"
		}
		if !hasReadme {
			continue
		}
		cat, err := r.world.Env.ReadFile(corpus.ReadFileIn{Path: path.Join(r.world.Root, parent, dir, "README.md")})
		if err != nil || !archiveLifecycle.MatchString(readNamed(cat.Data)) {
			continue
		}
		for _, name := range names {
			m := recordNameNumber.FindStringSubmatch(name)
			if m == nil || !strings.HasSuffix(strings.ToLower(name), ".md") || dateShapedName.MatchString(name) || taskShaped.MatchString(strings.TrimSuffix(name, ".md")) {
				continue
			}
			data, err := r.world.Env.ReadFile(corpus.ReadFileIn{Path: path.Join(r.world.Root, parent, dir, name)})
			if err != nil || !recognisedAsRecord(r.world.Env, path.Join(r.world.Root, parent, dir, name), readNamed(data.Data), r.world.Root).OK {
				continue
			}
			n, _ := strconv.Atoi(m[1])
			out.Numbers = append(out.Numbers, n)
		}
	}
	return out
}

// cycles is check_cross_record_cycles. Its result does not depend on the asking record, so it is built once per
// corpus directory (concurrency.md row 23) and replayed; under a strictFrom demotion it runs on the record's own
// collector so each message is demoted as Python demotes it.
func (sh *shared) cycles(w checksio.World, recs recordIndex, dir string, errs *report.Findings) *report.Findings {
	if errs.Demotion != "" {
		return checksio.CheckCrossRecordCycles(checksio.CyclesIn{World: w, Records: recs, CorpusDir: dir, Errors: errs.Fork()}).Findings
	}
	key := w.Root + "\x00" + dir
	sh.mu.Lock()
	e := sh.cycs[key]
	if e == nil {
		e = &cycEntry{}
		sh.cycs[key] = e
	}
	sh.mu.Unlock()
	e.once.Do(func() {
		e.out = checksio.CheckCrossRecordCycles(checksio.CyclesIn{World: w, Records: recs, CorpusDir: dir, Errors: &report.Findings{}}).Findings
	})
	out := &report.Findings{}
	out.Merge(e.out)
	return out
}
