package inputs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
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
		b.WriteString(nodeLines(i, n))
	}
	for _, g := range gids {
		for _, in := range ix.Groups[g] {
			b.WriteString(setLine(g, nodeOf[in]))
		}
	}
	keys := make([]string, 0, len(ix.Entries))
	for k := range ix.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for ri, k := range keys {
		b.WriteString(entryLines(ri, ix.Entries[k]))
	}
	for _, l := range ix.Extra {
		b.WriteString(l + "\n")
	}
	return ixfile.Seal(b.String())
}

// nodeLines, setLine and entryLines are the file's lines for node i, for one input of set g, and for entry ri: Encode
// writes them, and bound measures with them what dropping an entry frees.
func nodeLines(i int, n Recorded) string {
	s := fmt.Sprintf("<n:%d> <qh:kind> %s .\n<n:%d> <qh:key> %s .\n<n:%d> <qh:sha> %s .\n", i, ixfile.Lit(n.ID.Kind), i, ixfile.Lit(n.ID.Key), i, ixfile.Lit(n.Val))
	if n.Sig != "" {
		s += fmt.Sprintf("<n:%d> <qh:stat> %s .\n", i, ixfile.Lit(n.Sig))
	}
	return s
}

func setLine(g string, i int) string {
	return fmt.Sprintf("<g:%s> <qh:reads> <n:%d> <g:%s> .\n", g, i, g)
}

func entryLines(ri int, e *Entry) string {
	r := fmt.Sprintf("<r:%d>", ri)
	return fmt.Sprintf("%s <qh:key> %s %s .\n%s <qh:inputs> <g:%s> %s .\n%s <qh:verdict> %s %s .\n",
		r, ixfile.Lit(e.Key), r, r, e.Group, r, r, ixfile.Lit(e.Verdict), r)
}

// Decode reads an index whole, or answers an error: there is no partial index.
func Decode(data []byte) (*Index, error) { return decode(data, nil) }

// decode reads an index. With keys nil it keeps every input set; with keys it keeps only the sets of the entries
// those keys name: every entry and every node is still read, and every line is still checked exactly as for the
// whole index, so a file that is no index is no index either way. The input sets are most of the file (one line
// per input of each set, and a run of single-record lints writes one set per record), and Validate asks only the
// sets of its keys, so a reader that kept them all paid for every worktree's sets to check its own.
func decode(data []byte, keys []string) (*Index, error) {
	body, err := ixfile.OpenBytes(data)
	if err != nil {
		return nil, err
	}
	_, body, _ = bytes.Cut(body, []byte("\n")) // the format line, checked by OpenBytes
	selective := keys != nil
	ix := EmptyIndex()
	// A set holds a copy of each node as it stood at the set's line. held marks a node some set took: a line that
	// changes it after that (late) is one the second pass cannot replay, so such a file is read whole instead.
	type node struct {
		Recorded
		held bool
	}
	nodes := map[string]*node{}
	late := false
	held := map[string]bool{} // a selective read: the ids of the input sets the file holds, kept or not
	recs := map[string]*Entry{}
	var order []string
	for rest := body; len(rest) > 0; {
		raw, next, _ := bytes.Cut(rest, []byte("\n")) // OpenBytes answers whole lines only
		rest = next
		line := string(raw)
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
				n = &node{}
				nodes[s] = n
			}
			late = late || n.held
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
			n.held = true
			id := strings.TrimSuffix(strings.TrimPrefix(s, "<g:"), ">")
			if selective {
				held[id] = true
			} else {
				ix.Groups[id] = append(ix.Groups[id], n.Recorded)
			}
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
		if _, ok := ix.Groups[e.Group]; e.Key == "" || !ok && !held[e.Group] {
			return nil, ixfile.ErrCorrupt
		}
		ix.Entries[e.Key] = e
	}
	if !selective {
		return ix, nil
	}
	if late {
		return decode(data, nil) // no writer orders a file so; read it whole rather than replay it wrong
	}
	// The second pass: only the lines of the sets kept. Every line was checked above, so a line is read again only
	// when its subject names a kept set.
	keep := map[string]bool{}
	for _, k := range keys {
		if e := ix.Entries[k]; e != nil {
			keep[e.Group] = true
		}
	}
	if len(keep) == 0 {
		return ix, nil
	}
	for rest := body; len(rest) > 0; {
		raw, next, _ := bytes.Cut(rest, []byte("\n"))
		rest = next
		end := bytes.IndexByte(raw, '>')
		if !bytes.HasPrefix(raw, []byte("<g:")) || end < 0 || !keep[string(raw[3:end])] {
			continue
		}
		_, _, o, _, err := ixfile.ParseQuad(string(raw))
		if err != nil {
			return nil, err
		}
		id := string(raw[3:end])
		ix.Groups[id] = append(ix.Groups[id], nodes[o].Recorded)
	}
	return ix, nil
}

// Load maps the file read-only and parses it; a missing, corrupt or other-format file is an empty index.
func Load(path string) *Index { return load(path, nil) }

// LoadFor is Load for a reader that asks only these keys: every entry, and the input sets of these keys' entries
// alone. Validate over it answers for these keys exactly as over Load's index. Save never starts from it: it lacks
// the other entries' sets, which a write must carry through.
func LoadFor(path string, keys []string) *Index {
	if keys == nil {
		keys = []string{}
	}
	return load(path, keys)
}

func load(path string, keys []string) *Index {
	data, release, err := ixfile.MapFile(path)
	if err != nil {
		return EmptyIndex()
	}
	defer release()
	ix, err := decode(data, keys)
	if err != nil {
		return EmptyIndex()
	}
	return ix
}

// KeyDir is the directory an entry was computed in, read from its key as its writer forms it. adr-lint's run key is
// the working directory, then each argument, NUL-separated (cli/lint runKey); adr-next's lock key is "adr-next lock
// KIND", the binary, the git root, then the task file (next lockKey). False for a key of neither shape, or one whose
// directory is not absolute: Save never drops such an entry for its directory.
func KeyDir(key string) (string, bool) {
	parts := strings.Split(key, "\x00")
	dir := ""
	if strings.HasPrefix(key, "adr-next lock ") {
		if len(parts) >= 4 {
			dir = parts[2]
		}
	} else if len(parts) >= 2 {
		dir = parts[0]
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return "", false
	}
	return dir, true
}

// DefaultMaxMB is the index's size budget when QH_ADR_LINT_INDEX_MAX_MB does not name one.
const DefaultMaxMB = 32

// maxBytes is the size Save keeps adr-lint's and adr-next's lines under: QH_ADR_LINT_INDEX_MAX_MB mebibytes when it
// is a whole number from 1 to 1048576, else DefaultMaxMB. Only the writer reads it, so it is not an input of any
// verdict.
func maxBytes() int {
	mb := DefaultMaxMB
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("QH_ADR_LINT_INDEX_MAX_MB"))); err == nil && v > 0 && v <= 1<<20 {
		mb = v
	}
	return mb << 20
}

// drop deletes the entries gone names, then the input sets no entry names any more.
func (ix *Index) drop(gone func(key string) bool) {
	for k := range ix.Entries {
		if gone(k) {
			delete(ix.Entries, k)
		}
	}
	ix.pruneGroups()
}

// pruneGroups deletes the input sets no entry names.
func (ix *Index) pruneGroups() {
	used := map[string]bool{}
	for _, e := range ix.Entries {
		used[e.Group] = true
	}
	for g := range ix.Groups {
		if !used[g] {
			delete(ix.Groups, g)
		}
	}
}

// ownSize is the bytes of an encoded index less adr's structure lines, which this writer carries and never drops.
func (ix *Index) ownSize(data []byte) int {
	n := len(data)
	for _, l := range ix.Extra {
		n -= len(l) + 1
	}
	return n
}

// place is a key's directory as the file system has it now: the path with links resolved, and whether it exists.
type place struct {
	path   string
	exists bool
}

// bound is the file a save writes: the merged index less what it no longer needs or cannot afford.
//
// First the entries of directories that no longer exist: a removed worktree's keys are never asked again, and
// nothing else ever dropped them, so the file grew with every worktree a clone ever had. Then, when adr-lint's and
// adr-next's lines are over the budget, entries go until those lines are back under three quarters of it, so the
// saves that follow do not evict again at once: the other directories first, a whole directory at a time, the
// heaviest first; then the older entries of this save's own directory, one at a time, the heaviest first. This
// save's own entries stay whenever the rest is gone and they fit the budget, and go only when they alone overflow it.
// A directory is compared with its links resolved, so a worktree named two ways (os.Getwd beside git's root) is one
// directory. adr's structure lines are carried through as they are and are not counted: they are adr's to bound.
func (ix *Index) bound(fresh []*Entry, budget int) []byte {
	places := map[string]place{}
	where := func(key string) (place, bool) {
		d, ok := KeyDir(key)
		if !ok {
			return place{}, false
		}
		p, seen := places[d]
		if !seen {
			// Existence is the directory's own answer; the link-resolved name only says which directory it is, so a
			// directory whose name cannot be resolved still exists under the name it has.
			p = place{path: filepath.Clean(d), exists: true}
			if _, err := os.Stat(d); errors.Is(err, fs.ErrNotExist) {
				p.exists = false
			} else if r, err := filepath.EvalSymlinks(d); err == nil {
				p.path = r
			}
			places[d] = p
		}
		return p, true
	}
	mine := map[string]bool{}
	here := map[string]bool{}
	for _, e := range fresh {
		mine[e.Key] = true
		if p, ok := where(e.Key); ok {
			here[p.path] = true
		}
	}
	ix.drop(func(k string) bool {
		p, ok := where(k)
		return !mine[k] && ok && !p.exists
	})
	data := ix.Encode()
	size := ix.ownSize(data)
	if size <= budget {
		return data
	}

	// What dropping an entry frees, in bytes of the file: its own lines, and its share of its input set's lines (a
	// set is shared among the entries that name it, a node among the inputs that read it). Measured with the lines
	// Encode writes, numbered as wide as this file numbers them, so a verdict's bytes count as much as a set's.
	refs := map[Recorded]int{}
	for _, in := range ix.Groups {
		for _, r := range in {
			refs[r]++
		}
	}
	setBytes := map[string]float64{}
	for g, in := range ix.Groups {
		for _, r := range in {
			setBytes[g] += float64(len(setLine(g, len(refs)))) + float64(len(nodeLines(len(refs), r)))/float64(refs[r])
		}
	}
	sharers := map[string]int{}
	for _, e := range ix.Entries {
		sharers[e.Group]++
	}
	cost := func(k string) float64 {
		e := ix.Entries[k]
		return float64(len(entryLines(len(ix.Entries), e))) + setBytes[e.Group]/float64(sharers[e.Group])
	}
	type unit struct {
		name string
		keys []string
		cost float64
	}
	others := map[string]*unit{}
	var older []*unit
	var own []string
	for k := range ix.Entries {
		switch p, ok := where(k); {
		case mine[k]:
			own = append(own, k)
		case ok && here[p.path]:
			older = append(older, &unit{name: k, keys: []string{k}, cost: cost(k)})
		default:
			u := others[p.path] // keys of neither writer's shape share one unit, named ""
			if u == nil {
				u = &unit{name: p.path}
				others[p.path] = u
			}
			u.keys = append(u.keys, k)
			u.cost += cost(k)
		}
	}
	heaviest := func(us []*unit) []*unit {
		sort.Slice(us, func(i, j int) bool {
			if us[i].cost != us[j].cost {
				return us[i].cost > us[j].cost
			}
			return us[i].name < us[j].name
		})
		return us
	}
	var phase []*unit
	for _, u := range others {
		phase = append(phase, u)
	}
	phases := [][]*unit{heaviest(phase), heaviest(older)}

	// Encode when the estimate says the file is back under the low mark, and at the end of each phase whatever it
	// says, so an estimate that ran short costs at most the rest of its phase; when the file is not under the mark,
	// what the dropped entries really freed corrects the estimate.
	low := budget / 4 * 3
	ratio := 1.0
	for _, us := range phases {
		freed := 0.0
		for i, u := range us {
			for _, k := range u.keys {
				delete(ix.Entries, k)
			}
			freed += u.cost
			if float64(size)-freed*ratio > float64(low) && i < len(us)-1 {
				continue
			}
			ix.pruneGroups()
			data = ix.Encode()
			was := size
			size = ix.ownSize(data)
			if size <= low {
				return data
			}
			if freed > 0 && was > size {
				ratio = float64(was-size) / freed
			}
			freed = 0
		}
	}
	if size <= budget {
		return data // every other entry is gone and this save's own fit: they stay
	}
	for _, k := range own {
		delete(ix.Entries, k)
	}
	ix.pruneGroups()
	return ix.Encode()
}

// Save merges fresh entries and their groups into the file under its lock: read the file as it is now, put each
// fresh entry over the one with its key, drop the groups no entry names, keep the file within its bound (bound),
// write a temp file, fsync, rename. Readers never take the lock; the rename is atomic, so a reader sees the old file
// or the new one. When another process holds the lock this one does not wait: its entries are dropped and the other
// writer's file stands (got=false).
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
	data := ix.bound(fresh, maxBytes())
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return false, err
	}
	_, err = f.Write(data)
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
		if _, read := ix.Groups[e.Group]; !read {
			continue // a set this index did not read (LoadFor of other keys) proves nothing: no input, no verdict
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
