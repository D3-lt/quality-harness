package checksio

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"adrlint/corpus"
)

// The checks of this package read the checkout and ask git. A fixture is a sample frozen from the source, so the test never
// does: it runs them over testdata/world.json.gz, a recording of every answer corpus.Env gave when the Python answers in
// fixtures.json.gz were made (same tree, same HEAD). To make it again, after gen.py, from a clean committed tree:
//
//	ADRLINT_FREEZE=testdata/world.json.gz go test ./checks/io -run TestFreezeWorld
//
// which replays the fixtures against the live tree through a recorder, and fails if they do not agree, so a recording that
// does not match the Python answers is never written.

// rec is one recorded answer; only the fields of its method are set. Err is the error text, NotExist an fs.ErrNotExist.
type rec struct {
	Data     []byte
	Stat     corpus.StatOut
	Entries  []corpus.Entry
	Git      corpus.GitOut
	Path     string
	Env      corpus.GetenvOut
	Err      string
	NotExist bool
}

type frozenEnv struct {
	Root    string
	Files   map[string]rec
	Stats   map[string]rec
	Dirs    map[string]rec
	Gits    map[string]rec
	Resolve map[string]rec
	Getenv  map[string]rec
}

func newFrozenEnv(root string) *frozenEnv {
	return &frozenEnv{Root: root, Files: map[string]rec{}, Stats: map[string]rec{}, Dirs: map[string]rec{}, Gits: map[string]rec{}, Resolve: map[string]rec{}, Getenv: map[string]rec{}}
}

func gitKey(in corpus.GitIn) string {
	return in.Dir + "\x00" + strings.Join(in.Args, "\x1f") + "\x00" + in.Stdin
}

func errRec(r *rec, err error) {
	if err != nil {
		r.Err, r.NotExist = err.Error(), errors.Is(err, fs.ErrNotExist)
	}
}

func (r rec) err(what string) error {
	switch {
	case r.NotExist:
		return &fs.PathError{Op: "open", Path: what, Err: fs.ErrNotExist}
	case r.Err != "":
		return errors.New(r.Err)
	}
	return nil
}

// recorder is the real Env that writes down every answer it gives.
type recorder struct {
	corpus.Env
	mu sync.Mutex
	w  *frozenEnv
}

func (r *recorder) put(m map[string]rec, key string, v rec, err error) {
	errRec(&v, err)
	r.mu.Lock()
	m[key] = v
	r.mu.Unlock()
}

func (r *recorder) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	out, err := r.Env.ReadFile(in)
	r.put(r.w.Files, in.Path, rec{Data: out.Data}, err)
	return out, err
}

func (r *recorder) Stat(in corpus.StatIn) (corpus.StatOut, error) {
	out, err := r.Env.Stat(in)
	r.put(r.w.Stats, in.Path, rec{Stat: out}, err)
	return out, err
}

func (r *recorder) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	out, err := r.Env.ListDir(in)
	r.put(r.w.Dirs, in.Path, rec{Entries: out.Entries}, err)
	return out, err
}

func (r *recorder) Git(in corpus.GitIn) (corpus.GitOut, error) {
	out, err := r.Env.Git(in)
	r.put(r.w.Gits, gitKey(in), rec{Git: out}, err)
	return out, err
}

func (r *recorder) Getenv(in corpus.GetenvIn) corpus.GetenvOut {
	out := r.Env.Getenv(in)
	r.put(r.w.Getenv, in.Name, rec{Env: out}, nil)
	return out
}

func (r *recorder) Resolve(in corpus.ResolveIn) (corpus.ResolveOut, error) {
	out, err := r.Env.Resolve(in)
	r.put(r.w.Resolve, in.Path, rec{Path: out.Path}, err)
	return out, err
}

// replayEnv answers from the recording and from nothing else: a question nobody recorded is an error, never the live tree.
// Writes, mkdir and the clock stay the embedded nil Env: the checks must not use them.
type replayEnv struct {
	corpus.Env
	w *frozenEnv
}

func missing(kind, key string) error {
	return errors.New("frozen world has no " + kind + " answer for " + key)
}

func (r replayEnv) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	e, ok := r.w.Files[in.Path]
	if !ok {
		return corpus.ReadFileOut{}, missing("read", in.Path)
	}
	return corpus.ReadFileOut{Data: e.Data}, e.err(in.Path)
}

func (r replayEnv) Stat(in corpus.StatIn) (corpus.StatOut, error) {
	e, ok := r.w.Stats[in.Path]
	if !ok {
		return corpus.StatOut{}, missing("stat", in.Path)
	}
	return e.Stat, e.err(in.Path)
}

func (r replayEnv) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	e, ok := r.w.Dirs[in.Path]
	if !ok {
		return corpus.ListDirOut{}, missing("list", in.Path)
	}
	return corpus.ListDirOut{Entries: e.Entries}, e.err(in.Path)
}

func (r replayEnv) Git(in corpus.GitIn) (corpus.GitOut, error) {
	e, ok := r.w.Gits[gitKey(in)]
	if !ok {
		return corpus.GitOut{}, missing("git", strings.Join(in.Args, " "))
	}
	return e.Git, e.err("git")
}

func (r replayEnv) Getenv(in corpus.GetenvIn) corpus.GetenvOut {
	return r.w.Getenv[in.Name].Env
}

func (r replayEnv) Resolve(in corpus.ResolveIn) (corpus.ResolveOut, error) {
	e, ok := r.w.Resolve[in.Path]
	if !ok {
		return corpus.ResolveOut{}, missing("resolve", in.Path)
	}
	return corpus.ResolveOut{Path: e.Path}, e.err(in.Path)
}

func worldOf(env corpus.Env, root string) World {
	return World{Env: env, Corpus: corpus.New(corpus.NewIn{Env: env, Root: root}), Root: root}
}

// frozenWorld is the World every test runs over: the recording, never the checkout.
func frozenWorld(t *testing.T) World {
	f, err := os.Open("testdata/world.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	fw := newFrozenEnv("")
	if err := json.NewDecoder(zr).Decode(fw); err != nil {
		t.Fatal(err)
	}
	return worldOf(replayEnv{w: fw}, fw.Root)
}

// TestFreezeWorld makes testdata/world.json.gz (see the top of this file). It does nothing unless ADRLINT_FREEZE names the
// file to write.
func TestFreezeWorld(t *testing.T) {
	dst := os.Getenv("ADRLINT_FREEZE")
	if dst == "" {
		t.Skip("set ADRLINT_FREEZE=<file> to record the world")
	}
	abs, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		t.Fatal(err)
	}
	fw := newFrozenEnv(root)
	replayFixtures(t, worldOf(&recorder{Env: corpus.Real{}, w: fw}, root))
	if t.Failed() {
		return
	}
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(f)
	if err := json.NewEncoder(zw).Encode(fw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
