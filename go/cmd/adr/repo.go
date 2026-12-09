package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"adrlint/adrdoc"
	"adrlint/corpus"
	"adrlint/grammar/rows"
	"adrlint/ixfile"
)

// app is one invocation: the repository it runs in and where its corpus and index are.
type app struct {
	env    corpus.Env
	opts   options
	top    string    // the repository's top, absolute
	dir    string    // the corpus directory, absolute
	rel    string    // the corpus directory relative to top, slash separated
	index  string    // the index file
	wtNode string    // this worktree's graph name in the index, <w:...>
	qh     string    // $(git common dir)/quality-harness: the index's, the claims' and the state lock's directory
	ready  readiness // adr-next's answer, for state next
	// beforeLock runs between reading readiness and taking the lock (try counts from 1; 0 is the window of a claim
	// the agent already holds, between reading claims.nq and taking the lock), lockHeld after each hold of
	// the state lock: test hooks, nil in the binary.
	beforeLock func(try int)
	lockHeld   func(time.Duration)
}

func open(env corpus.Env, opts options) (*app, error) {
	out, err := env.Git(corpus.GitIn{Args: []string{"rev-parse", "--show-toplevel", "--git-common-dir"}})
	if err != nil || out.Code != 0 {
		return nil, errors.New("not inside a git repository (git rev-parse failed)")
	}
	lines := strings.Split(strings.TrimRight(out.Stdout, "\n"), "\n")
	if len(lines) != 2 {
		return nil, fmt.Errorf("git rev-parse answered %q", out.Stdout)
	}
	top, common := lines[0], lines[1]
	if !filepath.IsAbs(common) {
		r, err := env.Resolve(corpus.ResolveIn{Path: common})
		if err != nil {
			return nil, err
		}
		common = r.Path
	}
	rel := path.Clean(filepath.ToSlash(opts.dir))
	if rel == "." || strings.HasPrefix(rel, "../") || path.IsAbs(rel) {
		return nil, fmt.Errorf("--dir %q is not a directory inside the repository", opts.dir)
	}
	index := filepath.Join(common, "quality-harness", "adr.index")
	if o := env.Getenv(corpus.GetenvIn{Name: "QH_ADR_LINT_INDEX_FILE"}); o.Set && o.Value != "" {
		index = o.Value
	}
	return &app{env: env, opts: opts, top: top, dir: filepath.Join(top, filepath.FromSlash(rel)), rel: rel, index: index, qh: filepath.Join(common, "quality-harness"),
		wtNode: "<w:" + ixfile.Sum256(top)[:16] + ">"}, nil
}

// relOf is a corpus file's path relative to the repository's top, slash separated.
func (a *app) relOf(abs string) string {
	r, err := filepath.Rel(a.top, abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(r)
}

// ---- the corpus on disk ----

type task struct {
	n    int
	id   string // T3
	path string // absolute
}

type record struct {
	n      int
	id     string // ADR-007, as its file names it
	stem   string // ADR-007-the-slug
	path   string // absolute
	tasks  []task // by number
	readme string // absolute path of tasks/README.md, "" when absent
}

func (r record) tasksDir() string { return filepath.Join(filepath.Dir(r.path), r.stem, "tasks") }

func (r record) task(id string) (task, bool) {
	for _, t := range r.tasks {
		if t.id == id {
			return t, true
		}
	}
	return task{}, false
}

var (
	recordFile = regexp.MustCompile(`^(ADR-(\d+))-.+\.md$`)
	taskFile   = regexp.MustCompile(`^T(\d+)-.+\.md$`)
	nodeID     = regexp.MustCompile(`^(?i)(?:ADR-?)?0*(\d{1,4})(?:[/-]T(\d+))?$`)
)

// scan lists the corpus: every record file and its tasks, read from the directory, never from the index.
func (a *app) scan() ([]record, error) {
	ls, err := a.env.ListDir(corpus.ListDirIn{Path: a.dir})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []record
	for _, e := range ls.Entries {
		m := recordFile.FindStringSubmatch(e.Name)
		if e.IsDir || m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		r := record{n: n, id: m[1], stem: strings.TrimSuffix(e.Name, ".md"), path: filepath.Join(a.dir, e.Name)}
		if tl, err := a.env.ListDir(corpus.ListDirIn{Path: r.tasksDir()}); err == nil {
			for _, te := range tl.Entries {
				if te.IsDir {
					continue
				}
				if te.Name == "README.md" {
					r.readme = filepath.Join(r.tasksDir(), te.Name)
				} else if tm := taskFile.FindStringSubmatch(te.Name); tm != nil {
					tn, _ := strconv.Atoi(tm[1])
					r.tasks = append(r.tasks, task{n: tn, id: "T" + tm[1], path: filepath.Join(r.tasksDir(), te.Name)})
				}
			}
			sort.Slice(r.tasks, func(i, j int) bool { return r.tasks[i].n < r.tasks[j].n })
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].n < out[j].n })
	return out, nil
}

// node is a resolved ADR-N[/Tn].
type node struct {
	rec  record
	task *task
}

func (n node) subject() string {
	if n.task != nil {
		return "<a:" + n.rec.id + "/" + n.task.id + ">"
	}
	return "<a:" + n.rec.id + ">"
}

func (n node) name() string { return strings.TrimSuffix(strings.TrimPrefix(n.subject(), "<a:"), ">") }

func (n node) path() string {
	if n.task != nil {
		return n.task.path
	}
	return n.rec.path
}

// resolve finds a node; wantTask says whether a /Tn is required (1), forbidden (-1) or either (0).
func resolve(recs []record, id string, wantTask int) (node, error) {
	m := nodeID.FindStringSubmatch(id)
	if m == nil {
		return node{}, refuse("%q is not ADR-N or ADR-N/Tn", id)
	}
	if wantTask > 0 && m[2] == "" {
		return node{}, refuse("%q names a record; this command takes a task, ADR-N/Tn", id)
	}
	if wantTask < 0 && m[2] != "" {
		return node{}, refuse("%q names a task; this command takes a record, ADR-N", id)
	}
	n, _ := strconv.Atoi(m[1])
	for _, r := range recs {
		if r.n != n {
			continue
		}
		if m[2] == "" {
			return node{rec: r}, nil
		}
		t, ok := r.task("T" + strings.TrimLeft(m[2], "0"))
		if !ok {
			return node{}, refuse("%s has no task T%s", r.id, m[2])
		}
		return node{rec: r, task: &t}, nil
	}
	return node{}, refuse("no record ADR-%d in %s", n, a2s(recs))
}

func a2s(recs []record) string { return fmt.Sprintf("the corpus (%d records)", len(recs)) }

// structureFile says whether a repository-relative path is one this tool writes: a record, a task file, a tasks README.
func (a *app) structureFile(rel string) bool {
	rest, ok := strings.CutPrefix(rel, a.rel+"/")
	if !ok {
		return false
	}
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 1:
		return recordFile.MatchString(parts[0])
	case len(parts) == 3 && parts[1] == "tasks" && recordFile.MatchString(parts[0]+".md"):
		return parts[2] == "README.md" || taskFile.MatchString(parts[2])
	}
	return false
}

func (a *app) read(p string) (string, error) {
	out, err := a.env.ReadFile(corpus.ReadFileIn{Path: p})
	if err != nil {
		return "", err
	}
	return string(out.Data), nil
}

func (a *app) parse(p string) (adrdoc.Doc, string, error) {
	text, err := a.read(p)
	if err != nil {
		return adrdoc.Doc{}, "", err
	}
	d, err := adrdoc.Parse(adrdoc.ParseIn{Text: text})
	if err != nil {
		return adrdoc.Doc{}, text, refuse("%s: %v", a.relOf(p), err)
	}
	return d.Doc, text, nil
}

// slug is the file-name form of a title: lower case letters and digits, runs of anything else one hyphen.
func slug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.TrimRight(b.String(), "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	if s == "" {
		s = "untitled"
	}
	return s
}

// cells splits a table row into its cells as GFM reads it.
func cells(line string) []string { return rows.GFMTableCells(rows.CellsIn{Line: line}).Cells }
