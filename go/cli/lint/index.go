package lint

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"adrlint/corpus"
	"adrlint/inputs"
)

// The adr index (docs/port/adr-index.md): a record's verdict is kept with every input its lint read, and reused only
// when each of those inputs answers the same today. One file, N-Quads text (package inputs, store.go), under git's
// common directory, so every worktree of a clone shares it and git never tracks it.
//
// What a verdict depends on is recorded, never listed by hand: the lint runs over a recorder (package inputs) placed
// directly over the process (Real), under the run's cache, so every question that reaches the outside is noted,
// whichever record, read model or memo asked it. The records linted in one process share their read models, so
// their questions cannot be told apart; they share one input set (a group), and any change to it re-lints them all.
// The input set of the run is what the run asked: complete by construction, since the lint is a function of the
// answers it got (and of the run inputs, which no Env call carries).

type verdict struct {
	Out     string   `json:"out"`
	Err     string   `json:"err"`
	Text    string   `json:"text"`
	Code    int      `json:"code"`
	Survive *survive `json:"survive,omitempty"`
}

func (v verdict) command(key int) command {
	return command{Key: key, Text: v.Text, Out: v.Out, Err: v.Err, Code: v.Code, Survive: v.Survive}
}

// indexOff names why the index is not used in this process, or "" when it is.
func indexOff(env corpus.Env) string {
	if v := env.Getenv(corpus.GetenvIn{Name: "QH_ADR_LINT_INDEX"}); v.Set && (v.Value == "off" || v.Value == "0") {
		return "QH_ADR_LINT_INDEX=off"
	}
	// The diagnosis hooks print what the run did (subprocess counts, per-record times): a reused verdict changes that.
	for _, k := range []string{"ADR_LINT_STATS", "ADR_LINT_CPUPROFILE", "ADR_LINT_TRACE"} {
		if os.Getenv(k) != "" && os.Getenv("QH_ADR_LINT_INDEX_PROFILE") == "" {
			return k
		}
	}
	return ""
}

// runKey is the entry's key: the working directory and the arguments, as one run of the gate would be asked.
func runKey(cwd string, args []string) string { return cwd + "\x00" + strings.Join(args, "\x00") }

// storable says whether a verdict can be written and read back exactly: N-Quads text is UTF-8 (the input set and
// the keys are inputs.Storable's).
func storable(v verdict) bool {
	ok := utf8.ValidString(v.Out) && utf8.ValidString(v.Err) && utf8.ValidString(v.Text)
	if v.Survive != nil {
		ok = ok && utf8.ValidString(v.Survive.Start) && utf8.ValidString(v.Survive.Key)
		for _, a := range v.Survive.Advice {
			ok = ok && utf8.ValidString(a)
		}
	}
	return ok
}

// ---- one run with the index ----

// indexed is a run's use of the index: what was valid at the start, and the records this run linted afresh.
type indexed struct {
	at    inputs.Where
	cwd   string
	run   []inputs.Recorded
	valid map[string]*inputs.Entry
	rec   *inputs.Rec // every question the misses asked
	sh    *shared     // the misses' read models, over rec
	mu    sync.Mutex
	fresh map[string]verdict
}

// openIndexed loads and validates the index for these argument lists; nil when the index is off or out of reach.
func openIndexed(env corpus.Env, argLists [][]string) *indexed {
	if indexOff(env) != "" {
		return nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	w, ok := inputs.Locate(cwd)
	if !ok {
		return nil
	}
	if o := env.Getenv(corpus.GetenvIn{Name: "QH_ADR_LINT_INDEX_FILE"}); o.Set && o.Value != "" {
		w.Path = o.Value
	}
	keys := make([]string, len(argLists))
	for i, a := range argLists {
		keys[i] = runKey(cwd, a)
	}
	t0 := time.Now()
	var run []inputs.Recorded
	var ix *inputs.Index
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); run = inputs.RunInputs(w) }() // hashing the binaries and reading the file overlap
	// Only these keys' input sets: the file holds every worktree's, and this run validates its own (LoadFor).
	go func() { defer wg.Done(); ix = inputs.LoadFor(w.Path, keys) }()
	wg.Wait()
	if os.Getenv("QH_ADR_LINT_INDEX_DEBUG") != "" {
		debugf("[adr-index] run inputs and load (%d entries) in %dms\n", len(ix.Entries), time.Since(t0).Milliseconds())
	}
	v := ix.Validate(keys, run)
	if os.Getenv("QH_ADR_LINT_INDEX_DEBUG") != "" {
		inputs.AskNanos.Range(func(k, v any) bool {
			debugf("[adr-index]   %-40s %6dms\n", k, v.(*atomic.Int64).Load()/1e6)
			return true
		})
		debugf("[adr-index] asked %d inputs in %dms, %d shows re-asked, checked %d groups in %dms; %d of %d keys valid\n",
			v.Asked, v.AskTime.Milliseconds(), v.Shows, v.Groups, v.CheckTime.Milliseconds(), len(v.Valid), len(keys))
	}
	rec := inputs.NewRec(env)
	return &indexed{at: w, cwd: cwd, run: run, valid: v.Valid, rec: rec, sh: newShared(rec), fresh: map[string]verdict{}}
}

// hit is the kept verdict of this argument list, when its inputs answer as they did; a verdict that does not read
// back as one is no hit.
func (x *indexed) hit(args []string) (verdict, bool) {
	if x == nil {
		return verdict{}, false
	}
	e := x.valid[runKey(x.cwd, args)]
	if e == nil {
		return verdict{}, false
	}
	var v verdict
	if json.Unmarshal([]byte(e.Verdict), &v) != nil {
		return verdict{}, false
	}
	return v, true
}

// lint runs one record afresh over the recorded read models.
func (x *indexed) lint(in lintIn) command {
	c := x.sh.lint(in)
	if c.Code != 2 { // exit 2 is could-not-run: an outside failure, never a verdict to keep
		x.mu.Lock()
		x.fresh[runKey(x.cwd, in.Args)] = verdict{Out: c.Out, Err: c.Err, Text: c.Text, Code: c.Code, Survive: c.Survive}
		x.mu.Unlock()
	}
	return c
}

// save writes this run's fresh verdicts with the input set the run asked, unless the lint did something the
// index cannot replay, or HEAD's tree moved while it ran (a git answer may then be from either side).
func (x *indexed) save() {
	if x == nil || len(x.fresh) == 0 || x.rec.Impure() != "" || inputs.TreeOf(x.at.Top) != x.at.Tree {
		return
	}
	asked := append(append([]inputs.Recorded(nil), x.run...), x.rec.Inputs()...)
	keys := make([]string, 0, len(x.fresh))
	for k := range x.fresh {
		keys = append(keys, k)
	}
	if !inputs.Storable(asked, keys) {
		return
	}
	g := inputs.GroupID(asked)
	var fresh []*inputs.Entry
	for _, k := range keys {
		if !storable(x.fresh[k]) {
			return
		}
		raw, err := json.Marshal(x.fresh[k])
		if err != nil {
			return
		}
		fresh = append(fresh, &inputs.Entry{Key: k, Group: g, Verdict: string(raw)})
	}
	got, err := inputs.Save(x.at.Path, map[string][]inputs.Recorded{g: asked}, fresh)
	debugf("[adr-index] save %d entries: written=%t err=%v\n", len(fresh), got, err)
}

// debugf appends to the file QH_ADR_LINT_INDEX_DEBUG names: never to the run's own streams, which the index must
// leave byte-identical. A file it cannot write is said on the process's standard error, where nothing else of the
// debug output goes: asked for and lost unseen is worse.
func debugf(format string, args ...any) {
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
		fmt.Fprintf(os.Stderr, "adr-lint: QH_ADR_LINT_INDEX_DEBUG: could not write: %v\n", err)
	}
}
