package corpus

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// Fake is Env in memory: a tree of files, scripted git answers, an environment map, a clock that only
// moves when told, and captured streams. Safe for concurrent use. Paths are slash paths.
type Fake struct {
	mu        sync.Mutex
	files     map[string][]byte
	dirs      map[string]bool
	links     map[string]string
	env       map[string]string
	git       map[string]GitOut
	gitCalls  []string
	now       time.Time
	out, err  bytes.Buffer
	failWrite bool
}

var _ Env = (*Fake)(nil)

// NewFakeIn seeds a Fake. Every field is optional.
type NewFakeIn struct {
	Files map[string]string // path -> content
	Env   map[string]string
	Now   time.Time
	Links map[string]string // symlink path -> target, used by Resolve
}

func NewFake(in NewFakeIn) *Fake {
	f := &Fake{files: map[string][]byte{}, dirs: map[string]bool{}, links: map[string]string{}, env: map[string]string{}, git: map[string]GitOut{}, now: in.Now}
	for p, text := range in.Files {
		f.files[path.Clean(p)] = []byte(text)
	}
	for k, v := range in.Env {
		f.env[k] = v
	}
	for k, v := range in.Links {
		f.links[path.Clean(k)] = path.Clean(v)
	}
	return f
}

func notExist(op, p string) error { return &fs.PathError{Op: op, Path: p, Err: fs.ErrNotExist} }

// dirExists: explicit, or an ancestor of a known file or directory. Caller holds mu.
func (f *Fake) dirExists(p string) bool {
	if p == "/" || p == "." || f.dirs[p] {
		return true
	}
	prefix := p + "/"
	for name := range f.files {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	for name := range f.dirs {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (f *Fake) ReadFile(in ReadFileIn) (ReadFileOut, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.files[path.Clean(in.Path)]
	if !ok {
		return ReadFileOut{}, notExist("open", in.Path)
	}
	return ReadFileOut{Data: append([]byte(nil), data...)}, nil
}

func (f *Fake) Stat(in StatIn) (StatOut, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := path.Clean(in.Path)
	if data, ok := f.files[p]; ok {
		return StatOut{Size: int64(len(data)), IsRegular: true}, nil
	}
	if f.dirExists(p) {
		return StatOut{IsDir: true}, nil
	}
	return StatOut{}, notExist("stat", in.Path)
}

func (f *Fake) ListDir(in ListDirIn) (ListDirOut, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := path.Clean(in.Path)
	if _, isFile := f.files[p]; isFile || !f.dirExists(p) {
		return ListDirOut{}, notExist("open", in.Path)
	}
	prefix := p + "/"
	if p == "/" {
		prefix = "/"
	}
	seen := map[string]bool{} // name -> isDir
	add := func(full string, isDir bool) {
		rest, ok := strings.CutPrefix(full, prefix)
		if !ok || rest == "" {
			return
		}
		name, deeper, _ := strings.Cut(rest, "/")
		seen[name] = seen[name] || isDir || deeper != ""
	}
	for name := range f.files {
		add(name, false)
	}
	for name := range f.dirs {
		add(name, true)
	}
	out := make([]Entry, 0, len(seen))
	for name, isDir := range seen {
		out = append(out, Entry{Name: name, IsDir: isDir})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return ListDirOut{Entries: out}, nil
}

// ScriptGitIn scripts the answer to `git <Args...>`; the working directory is not part of the key.
type ScriptGitIn struct {
	Args []string
	Out  GitOut
}

func (f *Fake) ScriptGit(in ScriptGitIn) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.git[strings.Join(in.Args, " ")] = in.Out
}

func (f *Fake) Git(in GitIn) (GitOut, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := strings.Join(in.Args, " ")
	f.gitCalls = append(f.gitCalls, key)
	out, ok := f.git[key]
	if !ok {
		return GitOut{}, fmt.Errorf("%w: git %s", ErrUnscripted, key)
	}
	return out, nil
}

// GitCalls lists the args of every git call so far, in call order.
func (f *Fake) GitCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.gitCalls...)
}

func (f *Fake) Getenv(in GetenvIn) GetenvOut {
	f.mu.Lock()
	defer f.mu.Unlock()
	value, set := f.env[in.Name]
	return GetenvOut{Value: value, Set: set}
}

func (f *Fake) Resolve(in ResolveIn) (ResolveOut, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := path.Clean(in.Path)
	for range 40 {
		changed := false
		for link, target := range f.links {
			if p == link || strings.HasPrefix(p, link+"/") {
				p = target + strings.TrimPrefix(p, link)
				changed = true
				break
			}
		}
		if !changed {
			return ResolveOut{Path: p}, nil
		}
	}
	return ResolveOut{}, errors.New("too many levels of symbolic links")
}

func (f *Fake) MkdirAll(in MkdirAllIn) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dirs[path.Clean(in.Path)] = true
	return nil
}

// FailAtomicWrites makes every later AtomicWrite fail and leave the old content, as a full disk would.
func (f *Fake) FailAtomicWrites(fail bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failWrite = fail
}

func (f *Fake) AtomicWrite(in AtomicWriteIn) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := path.Clean(in.Path)
	if f.failWrite {
		return &fs.PathError{Op: "write", Path: in.Path, Err: errors.New("no space left on device")}
	}
	if !f.dirExists(path.Dir(p)) {
		return notExist("open", in.Path)
	}
	f.files[p] = append([]byte(nil), in.Data...)
	return nil
}

// SetFile puts a file in the tree.
func (f *Fake) SetFile(p, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[path.Clean(p)] = []byte(text)
}

// File reads a file back, and says whether it exists.
func (f *Fake) File(p string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.files[path.Clean(p)]
	return string(data), ok
}

func (f *Fake) Write(in WriteIn) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if in.Stream == Stderr {
		f.err.WriteString(in.Text)
	} else {
		f.out.WriteString(in.Text)
	}
	return nil
}

func (f *Fake) Stdout() string { f.mu.Lock(); defer f.mu.Unlock(); return f.out.String() }
func (f *Fake) Stderr() string { f.mu.Lock(); defer f.mu.Unlock(); return f.err.String() }

func (f *Fake) Now(NowIn) NowOut { f.mu.Lock(); defer f.mu.Unlock(); return NowOut{Time: f.now} }

// Advance moves the clock; nothing else does.
func (f *Fake) Advance(d time.Duration) { f.mu.Lock(); defer f.mu.Unlock(); f.now = f.now.Add(d) }
