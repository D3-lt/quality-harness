package corpus

import (
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Corpus is the shared read-only view of one run over an Env.
type Corpus struct {
	env  Env
	root string

	trackedOnce sync.Once
	tracked     TrackedOut
	index       atomic.Pointer[listedPaths]

	mu    sync.Mutex
	shows map[string]*showEntry
}

type showEntry struct {
	once sync.Once
	out  ShowHeadOut
}

type NewIn struct {
	Env  Env
	Root string // the git root; every git call runs there
}

func New(in NewIn) *Corpus {
	return &Corpus{env: in.Env, root: in.Root, shows: map[string]*showEntry{}}
}

// TrackedOut is what git lists: tracked files plus untracked files it does not ignore
// (tracked_or_unignored_paths). OK=false is "could not look" and is never an empty tree.
// Paths (sorted by code point) and Set are shared between callers: read only.
type TrackedOut struct {
	Paths []string
	Set   map[string]struct{}
	OK    bool
}

// Tracked asks git once per Corpus, however many callers or workers ask.
func (c *Corpus) Tracked() TrackedOut {
	if c == nil {
		return TrackedOut{}
	}
	c.trackedOnce.Do(func() { c.tracked = c.listTracked() })
	return c.tracked
}

// The full listing includes untracked files. Keep only the exceptions beside
// the shared set, including names with more than one index stage.
type listedPaths struct {
	all, uncertain map[string]struct{}
}

type IndexedPathIn struct {
	Root string // slash form of the repository root
	Path string // repository-relative Git spelling
}

type IndexedPathOut struct {
	Proven bool // false means the caller must still ask Git
}

// IndexedPath checks an existing observation. A single-task reader that never
// needed Tracked must not pay for a repository-wide scan to check one file.
func (c *Corpus) IndexedPath(in IndexedPathIn) IndexedPathOut {
	if c == nil || in.Root == "" || filepath.ToSlash(c.root) != in.Root {
		return IndexedPathOut{}
	}
	list := c.index.Load()
	if list == nil {
		return IndexedPathOut{}
	}
	_, listed := list.all[in.Path]
	_, uncertain := list.uncertain[in.Path]
	if !listed || uncertain || !fs.ValidPath(in.Path) || in.Path == "." ||
		strings.ContainsAny(in.Path, "\\:*?[\x00\r\n\t\ufffd") {
		return IndexedPathOut{}
	}
	// Git can refuse a path beyond a symlink, even when the index names it.
	if dir := path.Dir(in.Path); dir != "." {
		parent := filepath.ToSlash(filepath.Join(c.root, filepath.FromSlash(dir)))
		resolved, err := c.env.Resolve(ResolveIn{Path: parent})
		if err != nil || filepath.ToSlash(resolved.Path) != parent {
			return IndexedPathOut{}
		}
	}
	return IndexedPathOut{Proven: true}
}

// Repository and pathspec overrides can change the interpretation of a
// path-limited Git command. Leave those questions to the command itself.
func (c *Corpus) standardGitPaths() bool {
	for _, name := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_CEILING_DIRECTORIES",
		"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS",
	} {
		if c.env.Getenv(GetenvIn{Name: name}).Set {
			return false
		}
	}
	return true
}

func (c *Corpus) listTracked() TrackedOut {
	lists := [2][]string{
		{"-c", "core.quotePath=false", "ls-files", "-z"},
		{"-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z"},
	}
	var outs [2]GitOut
	var errs [2]error
	var wg sync.WaitGroup
	for i := range lists {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], errs[i] = c.env.Git(GitIn{Dir: c.root, Args: lists[i], Timeout: 30 * time.Second})
		}()
	}
	wg.Wait()
	set := map[string]struct{}{}
	uncertain := map[string]struct{}{}
	complete := true
	for i, out := range outs {
		if errs[i] != nil || out.Code != 0 {
			return TrackedOut{}
		}
		for raw := out.Stdout; raw != ""; {
			p, next, terminated := strings.Cut(raw, "\x00")
			raw = next
			if !terminated || p == "" {
				complete = false
			}
			if p == "" {
				continue
			}
			if _, duplicate := set[p]; i != 0 || duplicate {
				uncertain[p] = struct{}{}
			}
			set[p] = struct{}{}
		}
	}
	paths := make([]string, 0, len(set))
	for p := range set {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	if complete && len(set) != 0 && c.standardGitPaths() {
		c.index.Store(&listedPaths{all: set, uncertain: uncertain})
	}
	return TrackedOut{Paths: paths, Set: set, OK: true}
}

type ShowHeadIn struct{ Path string } // repository-relative, slash separated
type ShowHeadOut struct {
	Text string
	OK   bool // false: HEAD does not hold the path, or git could not say
}

// ShowHead is `git show HEAD:<path>`, read once per path per run.
func (c *Corpus) ShowHead(in ShowHeadIn) ShowHeadOut {
	if c == nil {
		return ShowHeadOut{}
	}
	c.mu.Lock()
	entry := c.shows[in.Path]
	if entry == nil {
		entry = &showEntry{}
		c.shows[in.Path] = entry
	}
	c.mu.Unlock()
	entry.once.Do(func() {
		out, err := c.env.Git(GitIn{Dir: c.root, Args: []string{"show", "HEAD:" + in.Path}})
		if err == nil && out.Code == 0 {
			entry.out = ShowHeadOut{Text: out.Stdout, OK: true}
		}
	})
	return entry.out
}

type ConfigGetIn struct{ Key string }
type ConfigGetOut struct {
	Value string
	Set   bool // the key has a value
	OK    bool // git answered (exit 0 or 1); false is "could not look"
}

// ConfigGet is `git config --get <key>`: exit 1 is a clean "not set".
func (c *Corpus) ConfigGet(in ConfigGetIn) ConfigGetOut {
	if c == nil {
		return ConfigGetOut{}
	}
	out, err := c.env.Git(GitIn{Dir: c.root, Args: []string{"config", "--get", in.Key}})
	switch {
	case err != nil:
		return ConfigGetOut{}
	case out.Code == 0:
		return ConfigGetOut{Value: strings.TrimSuffix(out.Stdout, "\n"), Set: true, OK: true}
	case out.Code == 1:
		return ConfigGetOut{OK: true}
	}
	return ConfigGetOut{}
}

type ReadTextIn struct{ Path string }
type ReadTextOut struct{ Text string }

// ReadText reads a file as Python's read_text(errors="replace", encoding="utf-8") does.
func (c *Corpus) ReadText(in ReadTextIn) (ReadTextOut, error) {
	out, err := c.env.ReadFile(ReadFileIn{Path: in.Path})
	if err != nil {
		return ReadTextOut{}, err
	}
	return ReadTextOut{Text: DecodeReplace(out.Data)}, nil
}

// DecodeReplace decodes UTF-8 like Python's errors="replace": one U+FFFD per maximal invalid
// subpart (a truncated sequence is one), where Go's own conversion writes one per byte.
func DecodeReplace(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || size > 1 {
			sb.WriteRune(r)
			i += size
			continue
		}
		sb.WriteRune(utf8.RuneError)
		i += invalidLen(b[i:])
	}
	return sb.String()
}

// invalidLen is the length of the maximal prefix of b that could start a well-formed sequence (Unicode
// Table 3-7), at least 1. b[0] is known to start no valid sequence.
func invalidLen(b []byte) int {
	lo, hi := byte(0x80), byte(0xbf)
	need := 0
	switch lead := b[0]; {
	case lead >= 0xc2 && lead <= 0xdf:
		need = 1
	case lead == 0xe0:
		need, lo = 2, 0xa0
	case lead == 0xed:
		need, hi = 2, 0x9f
	case lead >= 0xe1 && lead <= 0xef:
		need = 2
	case lead == 0xf0:
		need, lo = 3, 0x90
	case lead == 0xf4:
		need, hi = 3, 0x8f
	case lead >= 0xf1 && lead <= 0xf3:
		need = 3
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(b) {
		if b[n] < lo || b[n] > hi {
			break
		}
		lo, hi = 0x80, 0xbf
		n++
	}
	return n
}
