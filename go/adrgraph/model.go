package adrgraph

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
)

// Record is one ADR record file and what this package reads of it.
type Record struct {
	N           int
	ID          string // ADR-007, as its file names it
	Path        string // repository-relative, slash separated
	Status      string // the status word, lower case; "" when the record has none
	StatusLine  int
	Governs     []string // the Governs declarations, as adr-lint reads them
	GovernsLine int
	Spec        string // the spec document the record names, "" when none
	Tasks       []*Task
	Readme      *Readme
	Text        string
}

// Task is one task file.
type Task struct {
	Rec        *Record
	N          int
	ID         string // T3
	Path       string
	Status     string // the task file's own Status word when it has one, else its README cell's word
	StatusAt   Loc    // where that word was read
	Deps       []Dep
	DepsLine   int
	Covers     []string
	CoversLine int
	Tests      []TestRow
	Fence      bool   // the Acceptance has a runnable fence
	Digest     string // sha256 of the normalized fence, as adr-verify takes it
	AccLine    int
	VLog       []VEntry
	Pointers   []Pointer
	Affected   []Affected
	Text       string
}

// Name is ADR-N/Tn.
func (t *Task) Name() string { return t.Rec.ID + "/" + t.ID }

// Loc is a file and a 1-based line.
type Loc struct {
	File string
	Line int
}

// Dep is one Depends-on entry: the record number and task it names (Rec 0 is the task's own record).
type Dep struct {
	Raw  string
	Rec  int
	Task string
}

// TestRow is one Tests-table row.
type TestRow struct {
	Name, File string
	Line       int
}

// VEntry is one Verification Log entry: its fields as adr-verify writes them.
type VEntry struct {
	Line     int
	Exit     string
	Digest   string // acceptance-sha256
	LockSHA  string
	LockFile string
	LockB64  string
}

// Pointer is a `path:N` or `path:N-M` cited in a task's prose.
type Pointer struct {
	File     string
	From, To int
	Line     int
}

// Affected is one Affected Files row: its paths and the identifiers its Why cell names.
type Affected struct {
	Files  []string
	Idents []string
	Line   int
}

// Readme is a tasks README and its task rows.
type Readme struct {
	Path string
	Rows []ReadmeRow
}

// ReadmeRow is one row of the README's ID table.
type ReadmeRow struct {
	ID, Link, Status string
	Line             int
}

// Graph is the whole corpus.
type Graph struct {
	Records   []*Record
	ByN       map[int]*Record
	Tracked   []string // what git lists; nil with TrackedOK false is could-not-look
	TrackedOK bool
}

// Task resolves a dependency of from.
func (g *Graph) Task(from *Task, d Dep) *Task {
	r := from.Rec
	if d.Rec != 0 {
		r = g.ByN[d.Rec]
	}
	if r == nil {
		return nil
	}
	for _, t := range r.Tasks {
		if t.ID == d.Task {
			return t
		}
	}
	return nil
}

// LoadIn names the corpus. Every file is read through Env; Tracked is git's list (the command asks corpus.Corpus).
type LoadIn struct {
	Env       corpus.Env
	Top       string // the repository's top; Env paths are Top + "/" + a relative path
	Dir       string // the corpus directory, relative to Top
	Tracked   []string
	TrackedOK bool
}

type LoadOut struct {
	Graph    *Graph
	Unproven []Finding // files that could not be read or parsed
}

var (
	recordFile = regexp.MustCompile(`^(ADR-(\d+))-.+\.md$`)
	taskFile   = regexp.MustCompile(`^T(\d+)-.+\.md$`)
	qualDep    = regexp.MustCompile(`(?i)^ADR[- ]?0*(\d{1,4})[-/](T\d+)$`)
	pointerRe  = regexp.MustCompile("`([A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+\\.[A-Za-z0-9]+):(\\d+)(?:-(\\d+))?`")
	tickRe     = regexp.MustCompile("`([^`]+)`")
	identRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)?(?:\(\))?$`)
	specIDRe   = regexp.MustCompile(`\b(?:F-\d+|UC\d+-S\d+|NF-\d+)\b`)
	specPathRe = regexp.MustCompile(`docs/[^\s,;)` + "`" + `]+\.md`)
	linkRe     = regexp.MustCompile(`^\[(T\d+)\b[^\]]*\]\(([^)]+)\)$`)
	bareTaskRe = regexp.MustCompile(`^T\d+$`)
	fileLinkRe = regexp.MustCompile(`^\[[^\]]*\]\(([^)]+)\)$`)
)

func (in LoadIn) abs(rel string) string { return filepath.Join(in.Top, filepath.FromSlash(rel)) }

func (in LoadIn) read(rel string) (string, error) {
	out, err := in.Env.ReadFile(corpus.ReadFileIn{Path: in.abs(rel)})
	if err != nil {
		return "", err
	}
	return string(out.Data), nil
}

// Load reads every record, task file and tasks README under Dir.
func Load(in LoadIn) (LoadOut, error) {
	g := &Graph{ByN: map[int]*Record{}, Tracked: in.Tracked, TrackedOK: in.TrackedOK}
	var out LoadOut
	ls, err := in.Env.ListDir(corpus.ListDirIn{Path: in.abs(in.Dir)})
	if err != nil {
		return out, err
	}
	for _, e := range ls.Entries {
		m := recordFile.FindStringSubmatch(e.Name)
		if e.IsDir || m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		r := &Record{N: n, ID: m[1], Path: in.Dir + "/" + e.Name}
		text, err := in.read(r.Path)
		if err != nil {
			out.Unproven = append(out.Unproven, unproven("load", Loc{r.Path, 0}, r.ID, "", "could not read the record: "+err.Error()))
			continue
		}
		parseRecord(r, text)
		tdir := in.Dir + "/" + strings.TrimSuffix(e.Name, ".md") + "/tasks"
		tl, err := in.Env.ListDir(corpus.ListDirIn{Path: in.abs(tdir)})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			out.Unproven = append(out.Unproven, unproven("load", Loc{tdir, 0}, r.ID, "", "could not list its tasks: "+err.Error()))
		}
		if err == nil {
			for _, te := range tl.Entries {
				if te.IsDir {
					continue
				}
				p := tdir + "/" + te.Name
				if te.Name == "README.md" {
					text, err := in.read(p)
					if err != nil {
						out.Unproven = append(out.Unproven, unproven("load", Loc{p, 0}, r.ID, "", "could not read the README: "+err.Error()))
						continue
					}
					r.Readme = parseReadme(p, text)
					continue
				}
				tm := taskFile.FindStringSubmatch(te.Name)
				if tm == nil {
					continue
				}
				tn, _ := strconv.Atoi(tm[1])
				t := &Task{Rec: r, N: tn, ID: "T" + tm[1], Path: p}
				text, err := in.read(p)
				if err != nil {
					out.Unproven = append(out.Unproven, unproven("load", Loc{p, 0}, t.Name(), "", "could not read the task: "+err.Error()))
					continue
				}
				parseTask(t, text)
				r.Tasks = append(r.Tasks, t)
			}
			sort.Slice(r.Tasks, func(i, j int) bool { return r.Tasks[i].N < r.Tasks[j].N })
		}
		for _, t := range r.Tasks {
			if t.Status != "" || r.Readme == nil {
				continue
			}
			for _, row := range r.Readme.Rows {
				if row.ID == t.ID {
					t.Status = word(row.Status)
					t.StatusAt = Loc{r.Readme.Path, row.Line}
				}
			}
		}
		for _, t := range r.Tasks {
			if t.Status == "" {
				out.Unproven = append(out.Unproven, unproven("load", Loc{t.Path, 1}, t.Name(), "", "no status: the task file has no Status header and no README row gives one"))
			}
		}
		g.Records = append(g.Records, r)
		g.ByN[n] = r
	}
	sort.Slice(g.Records, func(i, j int) bool { return g.Records[i].N < g.Records[j].N })
	out.Graph = g
	return out, nil
}

// ---- a fence-aware line walk that keeps line numbers ----

type line struct {
	N       int
	Text    string
	Section string // the `## ` heading above, "" in the head
	Fenced  bool
}

func walk(text string) []line {
	var out []line
	section := ""
	var fence grammar.FenceOpenedOut
	in := false
	for i, ln := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		l := line{N: i + 1, Text: ln, Section: section}
		if in {
			l.Fenced = true
			if grammar.FenceCloses(grammar.FenceClosesIn{Line: ln, Marker: fence.Marker, Length: fence.Length}).Closes {
				in = false
			}
		} else if f := grammar.FenceOpened(grammar.FenceOpenedIn{Line: ln}); f.Opened {
			fence, in, l.Fenced = f, true, true
		} else if h := grammar.Heading(grammar.HeadingIn{Line: ln}); h.OK {
			section = h.Text
			l.Section = section
		}
		out = append(out, l)
	}
	return out
}

// header finds the first `**Name:** value` line of the head.
func header(ls []line, name string) (string, int) {
	prefix := "**" + name + ":**"
	for _, l := range ls {
		if l.Section != "" {
			break
		}
		if !l.Fenced && strings.HasPrefix(l.Text, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(l.Text, prefix)), l.N
		}
	}
	return "", 0
}

type table struct {
	Head []string
	Rows []tableRow
}

type tableRow struct {
	Cells []string
	Line  int
}

// tables lists the GFM tables of one section ("" is the head).
// "*" is every section.
func tables(ls []line, section string) []table {
	var out []table
	var cur *table
	for i, l := range ls {
		isRow := !l.Fenced && (section == "*" || l.Section == section) && strings.HasPrefix(strings.TrimSpace(l.Text), "|")
		if !isRow {
			cur = nil
			continue
		}
		if cur == nil {
			if i+1 < len(ls) && strings.Contains(ls[i+1].Text, "---") {
				out = append(out, table{Head: cells(l.Text)})
				cur = &out[len(out)-1]
			}
			continue
		}
		if strings.Contains(l.Text, "---") && len(cur.Rows) == 0 && strings.Trim(strings.TrimSpace(l.Text), "|-: ") == "" {
			continue
		}
		cur.Rows = append(cur.Rows, tableRow{Cells: cells(l.Text), Line: l.N})
	}
	return out
}

func cells(l string) []string {
	cs := rows.GFMTableCells(rows.CellsIn{Line: l}).Cells
	for i := range cs {
		cs[i] = strings.TrimSpace(cs[i])
	}
	return cs
}

func col(head []string, name string) int {
	for i, h := range head {
		if strings.EqualFold(h, name) {
			return i
		}
	}
	return -1
}

func cell(cs []string, i int) string {
	if i < 0 || i >= len(cs) {
		return ""
	}
	return cs[i]
}

func untick(s string) string { return strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "`")) }

func word(v string) string { return rows.StatusWord(rows.WordIn{Value: v}).Word }

func matcher(d string) func(string) bool {
	return checksio.Matcher(checksio.MatcherIn{Declaration: d}).Match
}

// ---- records ----

func parseRecord(r *Record, text string) {
	r.Text = text
	ls := walk(text)
	if st := rows.RecordStatus(rows.StatusIn{Text: text}); st.Found {
		r.Status = word(st.Value)
	}
	_, r.StatusLine = header(ls, "Status")
	_, r.GovernsLine = header(ls, "Governs")
	gv := checksio.Governs(checksio.GovernsIn{Text: text})
	for i, d := range gv.Declarations {
		if !gv.Outside[i] {
			r.Governs = append(r.Governs, d)
		}
	}
	if v, _ := header(ls, "Spec"); v != "" {
		r.Spec = specPathRe.FindString(v)
	}
}

// ---- tasks ----

func parseTask(t *Task, text string) {
	t.Text = text
	ls := walk(text)
	if v, n := header(ls, "Status"); n > 0 {
		t.Status, t.StatusAt = word(v), Loc{t.Path, n}
	}
	v, n := header(ls, "Depends-on")
	t.DepsLine = n
	split := grammar.SplitDependencies(grammar.SplitDependenciesIn{Value: v})
	for _, q := range split.Qualified {
		if m := qualDep.FindStringSubmatch(strings.ReplaceAll(q, " ", "-")); m != nil {
			rn, _ := strconv.Atoi(m[1])
			t.Deps = append(t.Deps, Dep{Raw: q, Rec: rn, Task: strings.ToUpper(m[2][:1]) + strings.TrimLeft(m[2][1:], "0")})
		}
	}
	for _, l := range split.Local {
		for _, id := range grammar.WordTIDs(grammar.WordTIDsIn{Text: l}).IDs {
			t.Deps = append(t.Deps, Dep{Raw: l, Task: "T" + strings.TrimLeft(id[1:], "0")})
		}
	}
	cv, cn := header(ls, "Covers")
	t.CoversLine = cn
	t.Covers = specIDRe.FindAllString(cv, -1)
	for _, tb := range tables(ls, "Tests") {
		ni, fi := col(tb.Head, "Test name"), col(tb.Head, "File")
		if ni < 0 || fi < 0 {
			continue
		}
		for _, r := range tb.Rows {
			t.Tests = append(t.Tests, TestRow{Name: untick(cell(r.Cells, ni)), File: untick(cell(r.Cells, fi)), Line: r.Line})
		}
	}
	for _, tb := range tables(ls, "Affected Files") {
		fi, wi := col(tb.Head, "File"), col(tb.Head, "Why")
		if fi < 0 {
			continue
		}
		for _, r := range tb.Rows {
			a := Affected{Line: r.Line}
			for _, m := range tickRe.FindAllStringSubmatch(cell(r.Cells, fi), -1) {
				if strings.Contains(m[1], "/") || strings.Contains(m[1], ".") {
					a.Files = append(a.Files, strings.TrimSpace(m[1]))
				}
			}
			for _, m := range tickRe.FindAllStringSubmatch(cell(r.Cells, wi), -1) {
				if s := strings.TrimSuffix(m[1], "()"); identRe.MatchString(m[1]) && !strings.Contains(s, "/") {
					a.Idents = append(a.Idents, s)
				}
			}
			if len(a.Files) > 0 {
				t.Affected = append(t.Affected, a)
			}
		}
	}
	var acc []string
	for _, l := range ls {
		switch {
		case l.Section == "Acceptance" && l.Text == "## Acceptance":
			t.AccLine = l.N
		case l.Section == "Acceptance":
			acc = append(acc, l.Text)
		case l.Section == "Verification Log" && !l.Fenced && strings.HasPrefix(l.Text, "- "):
			t.VLog = append(t.VLog, parseVEntry(l))
		}
		if l.Section != "Verification Log" && l.Section != "Mutation Log" && !l.Fenced {
			for _, m := range pointerRe.FindAllStringSubmatch(l.Text, -1) {
				from, _ := strconv.Atoi(m[2])
				to := from
				if m[3] != "" {
					to, _ = strconv.Atoi(m[3])
				}
				t.Pointers = append(t.Pointers, Pointer{File: m[1], From: from, To: to, Line: l.N})
			}
		}
	}
	if f := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Lines: acc}); f.Found {
		t.Fence = true
		t.Digest = grammar.AcceptanceDigest(grammar.AcceptanceDigestIn{Command: grammar.NormalizeAcceptance(grammar.NormalizeAcceptanceIn{Raw: f.Body}).Text}).Hex
	}
}

func parseVEntry(l line) VEntry {
	e := VEntry{Line: l.N}
	for _, f := range strings.Split(l.Text, " · ") {
		f = strings.TrimSpace(f)
		switch {
		case strings.HasPrefix(f, "exit "):
			e.Exit = strings.TrimPrefix(f, "exit ")
		case strings.HasPrefix(f, "acceptance-sha256:"):
			e.Digest = strings.TrimPrefix(f, "acceptance-sha256:")
		case strings.HasPrefix(f, "test-lock-sha256:"):
			e.LockSHA = strings.TrimPrefix(f, "test-lock-sha256:")
		case strings.HasPrefix(f, "test-lock-file:"):
			e.LockFile = strings.TrimPrefix(f, "test-lock-file:")
		case strings.HasPrefix(f, "test-lock-b64:"):
			e.LockB64 = strings.TrimPrefix(f, "test-lock-b64:")
		}
	}
	return e
}

// ---- README ----

// parseReadme reads the task rows of a tasks README: the tables with a Status column whose task column is ID or
// Task (the index), or, when the README has none, the tables with an ID column. The link is the task cell's or the
// File cell's.
func parseReadme(p, text string) *Readme {
	rd := &Readme{Path: p}
	all := tables(walk(text), "*")
	var use []table
	for _, tb := range all {
		if col(tb.Head, "Status") >= 0 && (col(tb.Head, "ID") >= 0 || col(tb.Head, "Task") >= 0) {
			use = append(use, tb)
		}
	}
	if len(use) == 0 {
		for _, tb := range all {
			if col(tb.Head, "ID") >= 0 {
				use = append(use, tb)
			}
		}
	}
	for _, tb := range use {
		ii := col(tb.Head, "ID")
		if ii < 0 {
			ii = col(tb.Head, "Task")
		}
		si, fi := col(tb.Head, "Status"), col(tb.Head, "File")
		for _, r := range tb.Rows {
			c := cell(r.Cells, ii)
			row := ReadmeRow{Status: cell(r.Cells, si), Line: r.Line}
			if m := linkRe.FindStringSubmatch(c); m != nil {
				row.ID, row.Link = m[1], path.Join(path.Dir(p), m[2])
			} else if bareTaskRe.MatchString(c) {
				row.ID = c
			} else {
				continue
			}
			if m := fileLinkRe.FindStringSubmatch(cell(r.Cells, fi)); m != nil {
				row.Link = path.Join(path.Dir(p), m[1])
			}
			rd.Rows = append(rd.Rows, row)
		}
	}
	return rd
}
