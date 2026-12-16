package inputs

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"adrlint/corpus"
)

// Validation: every distinct input is asked again, of the process itself (Real, no cache), concurrently; a Recorded
// set stands only when each of its inputs answers what it answered when it was Recorded. Some Git queries can be
// asked more cheaply with the same answer:
//   - `git show HEAD:<path>` answers from HEAD's tree alone: while the tree is the one the set Recorded, its answer
//     stands; when the tree moved, each is asked again.
//   - `git check-ignore` answers each path on its own: the calls with one directory and one argument list are asked
//     as one call over the union of their paths, and each call's answer is rebuilt from the per-path records.
//   - Literal lock path queries share bounded ls-files calls, retaining their individual answers.

func Valid(inputs []Recorded, run map[ID]string, now map[ID]string, shows *Shows) bool {
	treeKept := map[string]bool{} // dir -> HEAD's tree is the one this entry Recorded
	for _, in := range inputs {
		switch {
		case in.ID.Kind == KindTree:
			treeKept[in.ID.Key] = run[in.ID] == in.Val
		case in.ID.Kind == "run":
			if v, ok := run[in.ID]; !ok || v != in.Val {
				return false
			}
		case IsShowHead(in.ID):
		default:
			if now[in.ID] != in.Val {
				return false
			}
		}
	}
	for _, in := range inputs {
		if !IsShowHead(in.ID) {
			continue
		}
		dir, _, _ := ParseGitKey(in.ID.Key)
		if treeKept[dir] {
			continue
		}
		if shows.ask(in.ID) != in.Val {
			return false
		}
	}
	return true
}

func IsShowHead(id ID) bool {
	if id.Kind != KindGit {
		return false
	}
	_, args, stdin := ParseGitKey(id.Key)
	return stdin == "" && len(args) == 2 && args[0] == "show" && strings.HasPrefix(args[1], "HEAD:")
}

// Shows re-asks `git show HEAD:` inputs once each, for the sets whose HEAD tree moved.
type Shows struct {
	env  corpus.Env
	mu   sync.Mutex
	vals map[ID]string
}

// NewShows is an empty Shows over the process itself.
func NewShows() *Shows { return &Shows{env: corpus.Real{}, vals: map[ID]string{}} }

// Len is how many shows were re-asked.
func (s *Shows) Len() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.vals) }

func (s *Shows) ask(id ID) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.vals[id]; ok {
		return v
	}
	v := CurrentVal(id)
	s.vals[id] = v
	return v
}

// Ask asks every input once, the check-ignore calls as one call per (dir, args), the rest on NumCPU workers.
func Ask(todo map[ID]Recorded) map[ID]string {
	askStart.Store(time.Now().UnixNano())
	now := map[ID]string{}
	ignores := map[string][]ID{}
	var ids []ID
	for id := range todo {
		if g, ok := ignoreGroup(id); ok {
			ignores[g] = append(ignores[g], id)
			continue
		}
		ids = append(ids, id)
	}
	locks := planLocks(corpus.Real{}, ids)
	vals := make([]string, len(ids))
	var mu sync.Mutex
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				if n := todo[ids[i]]; n.Sig != "" && StatSig(n.ID.Key) == n.Sig {
					vals[i] = n.Val // the file is the one that was read: same size, mtime, ctime, inode
				} else if out, ok := locks.get(ids[i]); ok {
					vals[i] = ValGit(out, nil)
				} else {
					vals[i] = CurrentVal(ids[i])
				}
			}
		}()
	}
	for _, group := range ignores {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ti := time.Now()
			got := askIgnores(group)
			v, _ := AskNanos.LoadOrStore(fmt.Sprintf("check-ignore x%d", len(group)), new(atomic.Int64))
			v.(*atomic.Int64).Add(int64(time.Since(ti)))
			mu.Lock()
			for id, v := range got {
				now[id] = v
			}
			mu.Unlock()
		}()
	}
	for i := range ids {
		next <- i
	}
	close(next)
	wg.Wait()
	for i, id := range ids {
		now[id] = vals[i]
	}
	return now
}

// ignoreGroup is the (dir, args) of a `check-ignore -v -z --stdin` call, the calls that can be asked as one.
func ignoreGroup(id ID) (string, bool) {
	if id.Kind != KindGit {
		return "", false
	}
	dir, args, stdin := ParseGitKey(id.Key)
	has := map[string]bool{}
	for _, a := range args {
		has[a] = true
	}
	if !has["check-ignore"] || !has["-v"] || !has["-z"] || !has["--stdin"] || has["-n"] || has["--non-matching"] || stdin == "" {
		return "", false
	}
	return dir + "\x00" + strings.Join(args, "\x00"), true
}

// askIgnores asks one check-ignore over the union of the calls' paths, then rebuilds each call's answer: the
// records of its own paths, in its order, and exit 0 when one matched, 1 when none did. When the union call fails,
// or answers a record it cannot parse, each call is asked on its own.
func askIgnores(ids []ID) map[ID]string {
	out := map[ID]string{}
	dir, args, _ := ParseGitKey(ids[0].Key)
	seen := map[string]bool{}
	var union []string
	for _, id := range ids {
		_, _, stdin := ParseGitKey(id.Key)
		for _, p := range strings.Split(strings.TrimSuffix(stdin, "\x00"), "\x00") {
			if !seen[p] {
				seen[p] = true
				union = append(union, p)
			}
		}
	}
	res, err := corpus.Real{}.Git(corpus.GitIn{Dir: dir, Args: args, Stdin: strings.Join(union, "\x00") + "\x00", Timeout: GitTimeout(args)})
	byPath := map[string]string{}
	ok := err == nil && (res.Code == 0 || res.Code == 1)
	if ok {
		f := strings.Split(res.Stdout, "\x00")
		if len(f)%4 != 1 || f[len(f)-1] != "" {
			ok = false
		} else {
			for i := 0; i+4 <= len(f)-1; i += 4 {
				byPath[f[i+3]] = f[i] + "\x00" + f[i+1] + "\x00" + f[i+2] + "\x00" + f[i+3] + "\x00"
			}
		}
	}
	for _, id := range ids {
		if !ok {
			out[id] = CurrentVal(id)
			continue
		}
		_, _, stdin := ParseGitKey(id.Key)
		var b strings.Builder
		code := 1
		for _, p := range strings.Split(strings.TrimSuffix(stdin, "\x00"), "\x00") {
			if r, hit := byPath[p]; hit {
				b.WriteString(r)
				if !strings.HasPrefix(strings.SplitN(r, "\x00", 4)[2], "!") { // a negated pattern prints, but does not ignore
					code = 0
				}
			}
		}
		out[id] = ValGit(corpus.GitOut{Stdout: b.String(), Code: code}, nil)
	}
	return out
}

// CurrentVal asks one input again, of the process itself (Real): no cache, so the answer is today's.
// AskNanos is the time spent asking, by kind (QH_ADR_LINT_INDEX_DEBUG only reads it).
var AskNanos sync.Map
var askStart atomic.Int64 // unix nanos of the last Ask: debug timings only

func CurrentVal(id ID) string {
	t0 := time.Now()
	defer func() {
		k := id.Kind
		if id.Kind == KindGit {
			_, args, _ := ParseGitKey(id.Key)
			for _, a := range args {
				if !strings.HasPrefix(a, "-") && !strings.Contains(a, "=") {
					k += " " + a
					break
				}
			}
		}
		v, _ := AskNanos.LoadOrStore(k, new(atomic.Int64))
		v.(*atomic.Int64).Add(int64(time.Since(t0)))
		e, _ := AskNanos.LoadOrStore(k+" (last end, ms after start)", new(atomic.Int64))
		end := int64(time.Duration(time.Now().UnixNano()-askStart.Load()) / time.Millisecond * time.Millisecond)
		for old := e.(*atomic.Int64).Load(); end > old && !e.(*atomic.Int64).CompareAndSwap(old, end); old = e.(*atomic.Int64).Load() {
		}
	}()
	return valueOf(corpus.Real{}, id)
}

// valueOf asks one input of env and digests the answer as the recorder did.
func valueOf(env corpus.Env, id ID) string {
	switch id.Kind {
	case KindRead:
		out, err := env.ReadFile(corpus.ReadFileIn{Path: id.Key})
		return valRead(out, err)
	case KindStat:
		out, err := env.Stat(corpus.StatIn{Path: id.Key})
		return valStat(out, err)
	case KindList:
		out, err := env.ListDir(corpus.ListDirIn{Path: id.Key})
		return valList(out, err)
	case KindGit:
		dir, args, stdin := ParseGitKey(id.Key)
		out, err := env.Git(corpus.GitIn{Dir: dir, Args: args, Stdin: stdin, Timeout: GitTimeout(args)})
		return ValGit(out, err)
	case KindGetenv:
		return valGetenv(env.Getenv(corpus.GetenvIn{Name: id.Key}))
	case KindResolve:
		out, err := env.Resolve(corpus.ResolveIn{Path: id.Key})
		return valResolve(out, err)
	case KindNow:
		return ValNow(env.Now(corpus.NowIn{}))
	}
	return "\x00unknown kind " + id.Kind // never equal to a stored value: an input this binary cannot ask is changed
}

// ChangedIn is a recorded input set and the Env to ask it of again.
type ChangedIn struct {
	Env    corpus.Env
	Inputs []Recorded
}

// ChangedOut names the first input, in the set's order, that answers otherwise now; Changed false when none does.
type ChangedOut struct {
	Changed bool
	ID      ID
}

// Changed asks every input of the set again of in.Env, on at most NumCPU workers. A read whose file still carries the
// stat signature it was read under answers what it answered (as validation trusts it); every other input is asked.
func Changed(in ChangedIn) ChangedOut {
	differs := make([]bool, len(in.Inputs))
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < min(runtime.NumCPU(), len(in.Inputs)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				r := in.Inputs[i]
				if r.ID.Kind == KindRead && r.Sig != "" && StatSig(r.ID.Key) == r.Sig {
					continue
				}
				differs[i] = valueOf(in.Env, r.ID) != r.Val
			}
		}()
	}
	for i := range in.Inputs {
		next <- i
	}
	close(next)
	wg.Wait()
	for i, d := range differs {
		if d {
			return ChangedOut{Changed: true, ID: in.Inputs[i].ID}
		}
	}
	return ChangedOut{}
}
