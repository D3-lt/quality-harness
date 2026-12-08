package corpus

import (
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Corpus is the shared read-only view of one run over an Env.
type Corpus struct {
	env  Env
	root string

	trackedOnce sync.Once
	tracked     TrackedOut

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
	for i := range outs {
		if errs[i] != nil || outs[i].Code != 0 {
			return TrackedOut{}
		}
		for _, p := range strings.Split(outs[i].Stdout, "\x00") {
			if p != "" {
				set[p] = struct{}{}
			}
		}
	}
	paths := make([]string, 0, len(set))
	for p := range set {
		paths = append(paths, p)
	}
	sort.Strings(paths)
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
