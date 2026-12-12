package inputs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"adrlint/corpus"
	"adrlint/ixfile"
)

// The adr index file (docs/port/adr-index.md), N-Quads text, one statement per line:
//
//	<qh:index> <qh:format> "adr-index/1" .
//	<n:7> <qh:kind> "read" .   <n:7> <qh:key> "/repo/docs/adr/ADR-001.md" .   <n:7> <qh:sha> "b:<blob sha>" .
//	<g:ID> <qh:reads> <n:7> <g:ID> .                      an input set: every node it holds
//	<r:K> <qh:key> "<key>" <r:K> .
//	<r:K> <qh:inputs> <g:ID> <r:K> .                     the entry's input set
//	<r:K> <qh:verdict> "<json>" <r:K> .
//
// A node's value is part of the node: two runs that saw one input answer differently write two nodes. Every edge
// from a group to a node is a dependency. A file in another format, or with one line this reader cannot read, is no
// index at all: it is ignored and the next writer replaces it. The last line holds the sha256 of all the lines
// before it, so a value changed in place (a bit flipped on disk, a hand edit, a cut write) makes the file no index.
// Statements whose subject is adr's (<a:>, <w:>: the corpus structure, docs/port/adr-crud.md) are carried through
// unchanged; the grammar of the file is package ixfile's. adr-lint keeps a record's verdict here under its run key;
// adr-next keeps a task's lock findings under a key of its own; the verdict is each writer's JSON, kept as written.

// Entry is one kept answer: its key, the input set (group) it asked, and the answer as JSON.
type Entry struct {
	Key     string
	Group   string
	Verdict string
}

// Index is the parsed file: entries by key, input groups by id, and adr's structure lines, kept as read.
type Index struct {
	Entries map[string]*Entry
	Groups  map[string][]Recorded
	Extra   []string
}

// EmptyIndex is an index with nothing in it.
func EmptyIndex() *Index {
	return &Index{Entries: map[string]*Entry{}, Groups: map[string][]Recorded{}}
}

// GroupID names an input set by its content.
func GroupID(in []Recorded) string {
	var b strings.Builder
	for _, r := range in {
		b.WriteString(r.ID.Kind + "\x00" + r.ID.Key + "\x00" + r.Val + "\x01")
	}
	return Sum256(b.String())[:16]
}

// Storable says whether an input set and its keys can be written and read back exactly: N-Quads text is UTF-8. The
// verdict's own text is its writer's to check, before it is encoded.
func Storable(in []Recorded, keys []string) bool {
	for _, k := range keys {
		if !utf8.ValidString(k) {
			return false
		}
	}
	for _, r := range in {
		if !utf8.ValidString(r.ID.Key) || !utf8.ValidString(r.Val) {
			return false
		}
	}
	return true
}

// Where is the index file and the repository it serves.
type Where struct {
	Path, Top, Tree string
}

// Locate asks git in dir, in one call, where the index file is (under git's common directory, so every worktree of
// a clone shares it), the repository's top and HEAD's tree; false without a repository or a HEAD.
func Locate(dir string) (Where, bool) {
	out, err := corpus.Real{}.Git(corpus.GitIn{Dir: dir, Args: []string{"rev-parse", "--git-common-dir", "--show-toplevel", "HEAD^{tree}"}})
	if err != nil || out.Code != 0 {
		return Where{}, false
	}
	lines := strings.Split(strings.TrimRight(out.Stdout, "\n"), "\n")
	if len(lines) != 3 {
		return Where{}, false
	}
	common := lines[0]
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	return Where{Path: filepath.Join(common, "quality-harness", "adr.index"), Top: lines[1], Tree: lines[2]}, true
}

// TreeOf is HEAD's tree in dir: `git show HEAD:<path>` answers from it alone.
func TreeOf(dir string) string {
	out, err := corpus.Real{}.Git(corpus.GitIn{Dir: dir, Args: []string{"rev-parse", "HEAD^{tree}"}})
	if err != nil || out.Code != 0 {
		return ""
	}
	return strings.TrimSpace(out.Stdout)
}

// RunInputs are the questions no Env call carries: the binary itself (its code is the answer), the pysha beside it,
// the bash and git binaries and the environment git runs under, the day, and HEAD's tree under which the run's
// `git show HEAD:` answers were read (not compared like the others: validation re-asks those when the tree moved).
func RunInputs(w Where) []Recorded {
	var out []Recorded
	add := func(k, v string) { out = append(out, Recorded{ID: ID{Kind: "run", Key: k}, Val: v}) }
	exe, err := os.Executable()
	if err == nil {
		exe, _ = filepath.EvalSymlinks(exe)
	}
	add("exe-path", exe)
	add("exe", FileSum(exe))
	add("exe.pysha", FileSum(exe+".pysha"))
	for _, name := range []string{"bash", "git"} {
		p, err := exec.LookPath(name)
		if err != nil {
			p = "e:" + err.Error()
		}
		add(name, p+" "+FileSum(p))
	}
	var genv []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "GIT_") || strings.HasPrefix(name, "LC_") || name == "HOME" || name == "XDG_CONFIG_HOME" ||
			name == "PATH" || name == "LANG" || name == "LANGUAGE" || name == "TZ" || name == "PREFIX" ||
			name == "BASH_ENV" || name == "ENV" || name == "SHELLOPTS" || name == "BASHOPTS" || name == "POSIXLY_CORRECT" {
			genv = append(genv, kv)
		}
	}
	sort.Strings(genv)
	add("env", Sum256(strings.Join(genv, "\x00")))
	add("date", ValNow(corpus.Real{}.Now(corpus.NowIn{})))
	return append(out, Recorded{ID: ID{Kind: KindTree, Key: w.Top}, Val: w.Tree})
}

// FileSum is the sha256 of a file's bytes, or why it could not be read.
func FileSum(p string) string {
	if p == "" {
		return "e:none"
	}
	f, err := os.Open(p)
	if err != nil {
		return ErrVal(err)
	}
	defer f.Close()
	// The native executable is a large input. Hash it without holding
	// multiple copies of the entire binary on every index lookup.
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ErrVal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Encode is the file's text, sealed.
func (ix *Index) Encode() []byte {
	nodeOf := map[Recorded]int{}
	var nodes []Recorded
	gids := make([]string, 0, len(ix.Groups))
	for g := range ix.Groups {
		gids = append(gids, g)
	}
	sort.Strings(gids)
	for _, g := range gids {
		for _, in := range ix.Groups[g] {
			if _, ok := nodeOf[in]; !ok {
				nodeOf[in] = len(nodes)
				nodes = append(nodes, in)
			}
		}
	}
	var b strings.Builder
	b.WriteString(ixfile.FormatLine())
	for i, n := range nodes {
		fmt.Fprintf(&b, "<n:%d> <qh:kind> %s .\n<n:%d> <qh:key> %s .\n<n:%d> <qh:sha> %s .\n", i, ixfile.Lit(n.ID.Kind), i, ixfile.Lit(n.ID.Key), i, ixfile.Lit(n.Val))
		if n.Sig != "" {
			fmt.Fprintf(&b, "<n:%d> <qh:stat> %s .\n", i, ixfile.Lit(n.Sig))
		}
	}
	for _, g := range gids {
		for _, in := range ix.Groups[g] {
			fmt.Fprintf(&b, "<g:%s> <qh:reads> <n:%d> <g:%s> .\n", g, nodeOf[in], g)
		}
	}
	keys := make([]string, 0, len(ix.Entries))
	for k := range ix.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for ri, k := range keys {
		e := ix.Entries[k]
		r := fmt.Sprintf("<r:%d>", ri)
		fmt.Fprintf(&b, "%s <qh:key> %s %s .\n", r, ixfile.Lit(e.Key), r)
		fmt.Fprintf(&b, "%s <qh:inputs> <g:%s> %s .\n", r, e.Group, r)
		fmt.Fprintf(&b, "%s <qh:verdict> %s %s .\n", r, ixfile.Lit(e.Verdict), r)
	}
	for _, l := range ix.Extra {
		b.WriteString(l + "\n")
	}
	return ixfile.Seal(b.String())
}

// Decode reads an index whole, or answers an error: there is no partial index.
func Decode(data []byte) (*Index, error) {
	body, err := ixfile.Open(data)
	if err != nil {
		return nil, err
	}
	_, body, _ = strings.Cut(body, "\n") // the format line, checked by Open
	ix := EmptyIndex()
	nodes := map[string]*Recorded{}
	recs := map[string]*Entry{}
	var order []string
	for body != "" {
		line, rest, _ := strings.Cut(body, "\n") // Open answers whole lines only
		body = rest
		s, p, o, g, err := ixfile.ParseQuad(line)
		if err != nil {
			return nil, err
		}
		switch {
		case ixfile.Structural(s):
			ix.Extra = append(ix.Extra, line)
		case strings.HasPrefix(s, "<n:") && g == "":
			n := nodes[s]
			if n == nil {
				n = &Recorded{}
				nodes[s] = n
			}
			switch p {
			case "<qh:kind>":
				n.ID.Kind = o
			case "<qh:key>":
				n.ID.Key = o
			case "<qh:sha>":
				n.Val = o
			case "<qh:stat>":
				n.Sig = o
			default:
				return nil, ixfile.ErrCorrupt
			}
		case strings.HasPrefix(s, "<g:") && g == s && p == "<qh:reads>":
			n := nodes[o]
			if n == nil || n.ID.Kind == "" {
				return nil, ixfile.ErrCorrupt // nodes come before the groups that hold them
			}
			id := strings.TrimSuffix(strings.TrimPrefix(s, "<g:"), ">")
			ix.Groups[id] = append(ix.Groups[id], *n)
		case strings.HasPrefix(s, "<r:") && g == s:
			e := recs[s]
			if e == nil {
				e = &Entry{}
				recs[s] = e
				order = append(order, s)
			}
			switch p {
			case "<qh:key>":
				e.Key = o
			case "<qh:inputs>":
				e.Group = strings.TrimSuffix(strings.TrimPrefix(o, "<g:"), ">")
			case "<qh:verdict>":
				if !json.Valid([]byte(o)) {
					return nil, ixfile.ErrCorrupt
				}
				e.Verdict = o
			default:
				return nil, ixfile.ErrCorrupt
			}
		default:
			return nil, ixfile.ErrCorrupt
		}
	}
	for _, s := range order {
		e := recs[s]
		if _, ok := ix.Groups[e.Group]; e.Key == "" || !ok {
			return nil, ixfile.ErrCorrupt
		}
		ix.Entries[e.Key] = e
	}
	return ix, nil
}

// Load maps the file read-only and parses it; a missing, corrupt or other-format file is an empty index.
func Load(path string) *Index {
	data, release, err := ixfile.MapFile(path)
	if err != nil {
		return EmptyIndex()
	}
	defer release()
	ix, err := Decode(data)
	if err != nil {
		return EmptyIndex()
	}
	return ix
}

// Save merges fresh entries and their groups into the file under its lock: read the file as it is now, put each
// fresh entry over the one with its key, drop the groups no entry names, write a temp file, fsync, rename. Readers
// never take the lock; the rename is atomic, so a reader sees the old file or the new one. When another process holds
// the lock this one does not wait: its entries are dropped and the other writer's file stands (got=false).
func Save(path string, groups map[string][]Recorded, fresh []*Entry) (got bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	unlock, got, err := ixfile.TryLock(path + ".lock")
	if err != nil || !got {
		return false, err
	}
	defer unlock()
	ix := Load(path)
	for g, in := range groups {
		ix.Groups[g] = in
	}
	for _, e := range fresh {
		ix.Entries[e.Key] = e
	}
	used := map[string]bool{}
	for _, e := range ix.Entries {
		used[e.Group] = true
	}
	for g := range ix.Groups {
		if !used[g] {
			delete(ix.Groups, g)
		}
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return false, err
	}
	_, err = f.Write(ix.Encode())
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	return true, nil
}

// ValidateOut is what Validate found: the entries that stand, and what it took (for a debug line).
type ValidateOut struct {
	Valid                map[string]*Entry
	Asked, Shows, Groups int
	AskTime, CheckTime   time.Duration
}

// Validate answers, for each key asked, the stored entry when every input it read answers the same now.
func (ix *Index) Validate(keys []string, run []Recorded) ValidateOut {
	t0 := time.Now()
	runVals := map[ID]string{}
	for _, r := range run {
		runVals[r.ID] = r.Val
	}
	var cands []*Entry
	groups := map[string]bool{} // an entry is valid when its group is: each group is checked once
	todo := map[ID]Recorded{}
	for _, k := range keys {
		e := ix.Entries[k]
		if e == nil {
			continue
		}
		cands = append(cands, e)
		if _, seen := groups[e.Group]; seen {
			continue
		}
		groups[e.Group] = false
		for _, in := range ix.Groups[e.Group] {
			if in.ID.Kind != "run" && in.ID.Kind != KindTree && !IsShowHead(in.ID) {
				if old, ok := todo[in.ID]; !ok || old.Sig == "" {
					todo[in.ID] = in
				}
			}
		}
	}
	now := Ask(todo)
	t1 := time.Now()
	shows := NewShows()
	for g := range groups {
		groups[g] = Valid(ix.Groups[g], runVals, now, shows)
	}
	out := ValidateOut{Valid: map[string]*Entry{}, Asked: len(todo), Shows: shows.Len(), Groups: len(groups), AskTime: t1.Sub(t0), CheckTime: time.Since(t1)}
	for _, e := range cands {
		if groups[e.Group] {
			out.Valid[e.Key] = e
		}
	}
	return out
}
