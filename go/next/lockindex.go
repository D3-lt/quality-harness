package next

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf8"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/inputs"
)

// The lock reader's answers kept in adr.index (package inputs: the file, the recorder and the validation adr-lint
// uses). LockFindings is most of adr-next's time; its answer for one task is a function of the task's text and of
// what it asks of the outside, so it is computed over a recorder of its own (a World whose Env is that recorder;
// its memos are content-keyed and shared), kept under a key of the task file's path with the text's digest in the
// value and exactly those inputs, and reused while the text is that text and each input answers the same. One task's
// change re-reads that task alone, and its new answer replaces the old one: the index holds one entry per task file.

// Two call sites ask the lock reader with their own reading of the Verification Log, so each keeps its own answer.
const (
	lockBlocksDone = "blocks"   // isDone: checksio.LockBlocksDone
	lockFindings   = "findings" // unprovableEvidence: checksio.LockFindings over next's own section
)

// lockIndex is one query's use of the index, per git root, built by openLocks before settle's workers start.
type lockIndex struct {
	mu    sync.Mutex
	roots map[string]*lockRoot
}

// lockRoot is one root's index: where it is, the run inputs, what stood at the start, what this query computed.
type lockRoot struct {
	batch  corpus.Env // fresh lock listings shared only by this query's recorders
	at     inputs.Where
	run    []inputs.Recorded
	valid  map[string]*inputs.Entry
	groups map[string][]inputs.Recorded // the valid entries' input sets, to hand a readiness recorder on a hit
	fresh  []*inputs.Entry
	newSet map[string][]inputs.Recorded
}

// lockKey names one answer: the binary that computed it (adr and adr-next keep apart, so neither replaces the other's
// entries with ones the other cannot use: the binary is one of the run inputs), the kind, the root, the task file.
func lockKey(kind, root, path string) string {
	return "adr-next lock " + kind + "\x00" + exeName + "\x00" + root + "\x00" + path
}

// lockVerdict is a kept answer: the digest of the text it was computed for, and the blocks. A JSON object, so
// adr-lint before the shared index (which decodes every verdict as its own object) reads it as an entry, not as a
// corrupt file; what that reader writes back has neither field, and an entry without both is no answer.
type lockVerdict struct {
	Task   string    `json:"task"`
	Blocks *[]string `json:"blocks"`
}

// exeName is this process's binary's base name, "" when it cannot be told.
var exeName = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Base(exe)
}()

// indexOff says whether this query keeps no lock answers: the switch adr-lint reads, or no git root.
func (r *run) indexOff() bool {
	v := r.env.Getenv(corpus.GetenvIn{Name: "QH_ADR_LINT_INDEX"})
	return v.Set && (v.Value == "off" || v.Value == "0")
}

// openLocks loads and validates the index for the lock answers these pending tasks may ask, once per root.
func (r *run) openLocks(jobs []pendingTask) {
	if r.indexOff() {
		return
	}
	keys := map[string][]string{}
	for _, p := range jobs {
		if p.root == "" {
			continue
		}
		keys[p.root] = append(keys[p.root], lockKey(lockBlocksDone, p.root, p.path), lockKey(lockFindings, p.root, p.path))
	}
	r.locks.mu.Lock()
	defer r.locks.mu.Unlock()
	if r.locks.roots == nil {
		r.locks.roots = map[string]*lockRoot{}
	}
	for root, ks := range keys {
		if _, done := r.locks.roots[root]; done {
			continue
		}
		w, ok := inputs.Locate(root)
		if !ok {
			r.locks.roots[root] = nil
			continue
		}
		if o := r.env.Getenv(corpus.GetenvIn{Name: "QH_ADR_LINT_INDEX_FILE"}); o.Set && o.Value != "" {
			w.Path = o.Value
		}
		run := inputs.RunInputs(w)
		ix := inputs.LoadFor(w.Path, ks) // these tasks' input sets only; lr.groups reads no other
		v := ix.Validate(ks, run)
		lr := &lockRoot{at: w, run: run, valid: v.Valid, groups: map[string][]inputs.Recorded{}, newSet: map[string][]inputs.Recorded{}}
		// Record each logical ls-files query even when several share a Git
		// process. A caller's own recorder must still see its original calls.
		if r.scan != nil && r.adopt == nil {
			index := r.scan.tracked[root]
			if _, real := r.scan.lockEnv.(*scanReads); real && index != nil && len(index.locks) > 1 && index.stamp.current(root) {
				lr.batch = inputs.NewLockBatchGit(r.scan.lockEnv, filepath.ToSlash(root), index.locks)
			}
		}
		for _, e := range v.Valid {
			lr.groups[e.Group] = ix.Groups[e.Group]
		}
		r.locks.roots[root] = lr
		debugIndex("[adr-next-index] %s: %d keys, %d valid, asked %d inputs in %dms\n", root, len(ks), len(v.Valid), v.Asked, v.AskTime.Milliseconds())
	}
}

func (r *run) lockRootOf(root string) *lockRoot {
	r.locks.mu.Lock()
	defer r.locks.mu.Unlock()
	return r.locks.roots[root]
}

// Adopter is a recorder that can take inputs asked elsewhere: the readiness recorder of `adr state next`, which must
// ask again under its lock what a kept answer stood on. The caller names it (MainIn.Adopter); none, and a kept answer
// is used without handing its inputs on, which only a caller that asks nothing again may do.
type Adopter interface{ Adopt([]inputs.Recorded) }

// lockAnswer is the lock reader's blocks for one task file, kept or computed. compute runs the reader over the World given.
func (r *run) lockAnswer(kind, root, path, text string, compute func(checksio.World) []string) []string {
	lr := r.lockRootOf(root)
	if lr == nil {
		return compute(r.world(root))
	}
	key := lockKey(kind, root, path)
	sum := inputs.Sum256(text)
	if e := lr.valid[key]; e != nil {
		var v lockVerdict
		if json.Unmarshal([]byte(e.Verdict), &v) == nil && v.Task == sum && v.Blocks != nil {
			if r.adopt != nil {
				r.adopt.Adopt(lr.groups[e.Group])
			}
			return *v.Blocks
		}
	}
	shared := r.world(root)
	env := shared.Env
	if lr.batch != nil {
		env = lr.batch
	}
	rec := inputs.NewRec(env)
	w := checksio.World{Env: rec, Corpus: corpus.New(corpus.NewIn{Env: rec, Root: root}), Root: shared.Root, Run: shared.Run}
	blocks := compute(w)
	if rec.Impure() != "" {
		return blocks
	}
	for _, b := range blocks {
		if !utf8.ValidString(b) {
			return blocks
		}
	}
	kept := append([]string{}, blocks...)
	raw, err := json.Marshal(lockVerdict{Task: sum, Blocks: &kept})
	if err != nil {
		return blocks
	}
	asked := append(append([]inputs.Recorded(nil), lr.run...), rec.Inputs()...)
	if !inputs.Storable(asked, []string{key}) {
		return blocks
	}
	g := inputs.GroupID(asked)
	r.locks.mu.Lock()
	lr.fresh = append(lr.fresh, &inputs.Entry{Key: key, Group: g, Verdict: string(raw)})
	lr.newSet[g] = asked
	r.locks.mu.Unlock()
	return blocks
}

// saveLocks writes the answers this query computed, per root, unless HEAD's tree moved while it ran.
func (r *run) saveLocks() {
	r.locks.mu.Lock()
	defer r.locks.mu.Unlock()
	for root, lr := range r.locks.roots {
		if lr == nil || len(lr.fresh) == 0 || inputs.TreeOf(lr.at.Top) != lr.at.Tree {
			continue
		}
		got, err := inputs.Save(lr.at.Path, lr.newSet, lr.fresh)
		debugIndex("[adr-next-index] %s: save %d entries: written=%t err=%v\n", root, len(lr.fresh), got, err)
		lr.fresh, lr.newSet = nil, map[string][]inputs.Recorded{}
	}
}

// debugIndex appends to the file QH_ADR_LINT_INDEX_DEBUG names, never to the query's own streams; a file it cannot
// write is said on the process's standard error, since the line it was asked for is otherwise lost unseen.
func debugIndex(format string, args ...any) {
	p := os.Getenv("QH_ADR_LINT_INDEX_DEBUG")
	if p == "" {
		return
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_, err = fmt.Fprintf(f, format, args...)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "adr-next: QH_ADR_LINT_INDEX_DEBUG: could not write: %v\n", err)
	}
}
