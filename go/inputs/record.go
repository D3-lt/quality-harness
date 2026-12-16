package inputs

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"adrlint/corpus"
)

// Package inputs is the input recorder of the adr index (docs/port/adr-index.md) and its validation: a run over a Rec
// passes every question to the Env below it and notes the question and a digest of the answer. The same value
// functions answer at validation, over a fresh Real, so "unchanged" means the Env would answer the same today.
// adr-lint keeps its verdicts by the inputs a run asked; adr state next re-asks the inputs of a readiness answer
// under its lock, so a pick is never made from an answer the tree has moved past.

// start is when this process began: a file changed after start-2s is too new for StatSig to vouch for.
var start = time.Now()

// Input kinds. A kind is part of the input's id; the value is what the Env answered, digested.
const (
	KindRead    = "read"
	KindStat    = "stat"
	KindList    = "list"
	KindGit     = "git"
	KindGetenv  = "getenv"
	KindResolve = "resolve"
	KindNow     = "now"
	KindTree    = "tree" // HEAD's tree under which a run's `git show HEAD:` answers were read
)

// ID is one question: its kind and its key (a path, an env name, a git call).
type ID struct{ Kind, Key string }

// Rec is one record's Env: it forwards to Env and records each question once.
type Rec struct {
	corpus.Env
	mu     sync.Mutex
	seen   map[ID]string
	impure string            // non-empty: the lint did something the index cannot replay (a write), so it is not stored
	sigs   map[string]string // path -> StatSig, for the reads whose file did not change while it was read
}

func NewRec(inner corpus.Env) *Rec {
	return &Rec{Env: inner, seen: map[ID]string{}, sigs: map[string]string{}}
}

func (r *Rec) note(id ID, val string) {
	r.mu.Lock()
	if old, ok := r.seen[id]; ok && old != val {
		r.impure = "the same question answered twice differently: " + id.Kind + " " + id.Key
	}
	r.seen[id] = val
	r.mu.Unlock()
}

// Adopt takes inputs another recorder asked as this one's own: a kept answer used in place of a run stood on them, so
// whoever asks this recorder's inputs again asks those too. The run's own inputs (kind run, HEAD's tree) are not Env
// questions and are left out.
func (r *Rec) Adopt(in []Recorded) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range in {
		if x.ID.Kind == "run" || x.ID.Kind == KindTree {
			continue
		}
		if old, ok := r.seen[x.ID]; ok && old != x.Val {
			r.impure = "the same question answered twice differently: " + x.ID.Kind + " " + x.ID.Key
		}
		r.seen[x.ID] = x.Val
		if x.ID.Kind == KindRead && x.Sig != "" {
			if _, has := r.sigs[x.ID.Key]; !has {
				r.sigs[x.ID.Key] = x.Sig
			}
		}
	}
}

// Impure names what the run did that the index cannot replay (a write, one question answered two ways); "" for none.
func (r *Rec) Impure() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.impure
}

func (r *Rec) taint(why string) {
	r.mu.Lock()
	if r.impure == "" {
		r.impure = why
	}
	r.mu.Unlock()
}

func (r *Rec) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	before := StatSig(in.Path)
	out, err := r.Env.ReadFile(in)
	r.note(ID{KindRead, in.Path}, valRead(out, err))
	if err == nil && before != "" && StatSig(in.Path) == before {
		r.mu.Lock()
		r.sigs[in.Path] = before
		r.mu.Unlock()
	}
	return out, err
}

func (r *Rec) Stat(in corpus.StatIn) (corpus.StatOut, error) {
	out, err := r.Env.Stat(in)
	r.note(ID{KindStat, in.Path}, valStat(out, err))
	return out, err
}

func (r *Rec) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	out, err := r.Env.ListDir(in)
	r.note(ID{KindList, in.Path}, valList(out, err))
	return out, err
}

func (r *Rec) Git(in corpus.GitIn) (corpus.GitOut, error) {
	out, err := r.Env.Git(in)
	r.note(ID{KindGit, gitKey(in)}, ValGit(out, err))
	return out, err
}

func (r *Rec) Getenv(in corpus.GetenvIn) corpus.GetenvOut {
	out := r.Env.Getenv(in)
	r.note(ID{KindGetenv, in.Name}, valGetenv(out))
	return out
}

func (r *Rec) Resolve(in corpus.ResolveIn) (corpus.ResolveOut, error) {
	out, err := r.Env.Resolve(in)
	r.note(ID{KindResolve, in.Path}, valResolve(out, err))
	return out, err
}

func (r *Rec) Now(in corpus.NowIn) corpus.NowOut {
	out := r.Env.Now(in)
	r.note(ID{KindNow, ""}, ValNow(out))
	return out
}

func (r *Rec) MkdirAll(in corpus.MkdirAllIn) error {
	r.taint("mkdir " + in.Path)
	return r.Env.MkdirAll(in)
}

func (r *Rec) AtomicWrite(in corpus.AtomicWriteIn) error {
	r.taint("write " + in.Path)
	return r.Env.AtomicWrite(in)
}

func (r *Rec) Write(in corpus.WriteIn) error {
	r.taint("wrote to the process's own stream")
	return r.Env.Write(in)
}

// Inputs is what the run asked, sorted by id.
func (r *Rec) Inputs() []Recorded {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Recorded, 0, len(r.seen))
	for id, v := range r.seen {
		s := ""
		if id.Kind == KindRead {
			s = r.sigs[id.Key]
		}
		out = append(out, Recorded{id, v, s})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID.Kind != out[j].ID.Kind {
			return out[i].ID.Kind < out[j].ID.Kind
		}
		return out[i].ID.Key < out[j].ID.Key
	})
	return out
}

type Recorded struct {
	ID  ID
	Val string
	Sig string // a read's stat signature when it was read (StatSig); validation trusts Val while the file's matches
}

// gitKey is the git call as one string: dir, args, then the stdin text when there is one, so validation can ask
// the same call again.
func gitKey(in corpus.GitIn) string {
	k := in.Dir + "\x00" + strings.Join(in.Args, "\x00")
	if in.Stdin != "" {
		k += "\x01" + in.Stdin
	}
	return k
}

// ParseGitKey is gitKey read back.
func ParseGitKey(k string) (dir string, args []string, stdin string) {
	if i := strings.IndexByte(k, '\x01'); i >= 0 {
		k, stdin = k[:i], k[i+1:]
	}
	parts := strings.Split(k, "\x00")
	return parts[0], parts[1:], stdin
}

// GitTimeout is the longest budget any caller gives a git call (the tracked list and check-ignore: 30 s).
func GitTimeout([]string) time.Duration { return 30 * time.Second }

// Hash long strings in bounded chunks so a digest does not need a second
// allocation the size of the task. Sum256 treats every byte literally.
func Sum256(s string) string {
	if len(s) <= 32 {
		h := sha256.Sum256([]byte(s))
		return hex.EncodeToString(h[:])
	}
	digest := sha256.New()
	var block [4096]byte
	for len(s) > 0 {
		n := copy(block[:], s)
		digest.Write(block[:n])
		s = s[n:]
	}
	var sum [sha256.Size]byte
	return hex.EncodeToString(digest.Sum(sum[:0]))
}

// blobSHA is git's object id of a blob with these bytes, so a clean tracked file is checked against the index
// git already holds, without reading the file.
func blobSHA(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func ErrVal(err error) string { return "e:" + err.Error() }

func valRead(out corpus.ReadFileOut, err error) string {
	if err != nil {
		return ErrVal(err)
	}
	return "b:" + blobSHA(out.Data)
}

func valStat(out corpus.StatOut, err error) string {
	if err != nil {
		return ErrVal(err)
	}
	return fmt.Sprintf("s:%d:%t:%t", out.Size, out.IsDir, out.IsRegular)
}

func valList(out corpus.ListDirOut, err error) string {
	if err != nil {
		return ErrVal(err)
	}
	var b strings.Builder
	for _, e := range out.Entries {
		b.WriteString(e.Name)
		b.WriteString("\x00")
		b.WriteString(strconv.FormatBool(e.IsDir))
		b.WriteString("\x00")
	}
	return "l:" + Sum256(b.String())
}

func ValGit(out corpus.GitOut, err error) string {
	if err != nil {
		return ErrVal(err)
	}
	return fmt.Sprintf("g:%d:%s", out.Code, Sum256(out.Stdout))
}

// valGetenv keeps a digest, never the value: the index file must not carry an environment's secrets.
func valGetenv(out corpus.GetenvOut) string {
	if !out.Set {
		return "unset"
	}
	return "v:" + Sum256(out.Value)
}

func valResolve(out corpus.ResolveOut, err error) string {
	if err != nil {
		return ErrVal(err)
	}
	return "r:" + out.Path
}

// ValNow is the local date: the one use of the clock (a verification row dated after today) reads the day.
func ValNow(out corpus.NowOut) string { return "d:" + out.Time.Format("2006-01-02") }
