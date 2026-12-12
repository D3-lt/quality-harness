package lint

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"adrlint/corpus"
)

// cachedEnv is the file cache of a run: one read, stat and listing per path, shared by every record
// worker (docs/port/concurrency.md: read once, share read-only). Git, env and writes pass through.
type cachedEnv struct {
	corpus.Env
	prefix string
	mu     sync.Mutex
	reads  map[string]*readEntry
	stats  map[string]*statEntry
	lists  map[string]*listEntry
	gits   map[string]*gitEntry
}

type readEntry struct {
	once sync.Once
	out  corpus.ReadFileOut
	err  error
}
type statEntry struct {
	once sync.Once
	out  corpus.StatOut
	err  error
}
type listEntry struct {
	once sync.Once
	out  corpus.ListDirOut
	err  error
}

func newCachedEnv(inner corpus.Env) *cachedEnv {
	cwd, _ := os.Getwd()
	if cwd != "" && !strings.HasSuffix(cwd, string(filepath.Separator)) {
		cwd += string(filepath.Separator)
	}
	return &cachedEnv{Env: inner, prefix: cwd, reads: map[string]*readEntry{}, stats: map[string]*statEntry{}, lists: map[string]*listEntry{}, gits: map[string]*gitEntry{}}
}

// The CLI sees relative task paths while the record index uses absolute
// ones. Share that exact spelling in this run. Don't clean through a
// symlink, resolve a drive-relative path or discard a trailing separator.
func (c *cachedEnv) key(path string) string {
	p := filepath.FromSlash(path)
	if c.prefix != "" {
		if rel, ok := strings.CutPrefix(p, c.prefix); ok && filepath.IsLocal(rel) && filepath.Clean(rel) == rel {
			return rel
		}
	}
	return p
}

func (c *cachedEnv) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	key := c.key(in.Path)
	c.mu.Lock()
	e := c.reads[key]
	if e == nil {
		e = &readEntry{}
		c.reads[key] = e
	}
	c.mu.Unlock()
	e.once.Do(func() { e.out, e.err = c.Env.ReadFile(in) })
	return e.out, e.err
}

func (c *cachedEnv) Stat(in corpus.StatIn) (corpus.StatOut, error) {
	key := c.key(in.Path)
	c.mu.Lock()
	e := c.stats[key]
	if e == nil {
		e = &statEntry{}
		c.stats[key] = e
	}
	c.mu.Unlock()
	e.once.Do(func() { e.out, e.err = c.Env.Stat(in) })
	return e.out, e.err
}

func (c *cachedEnv) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	key := c.key(in.Path)
	c.mu.Lock()
	e := c.lists[key]
	if e == nil {
		e = &listEntry{}
		c.lists[key] = e
	}
	c.mu.Unlock()
	e.once.Do(func() { e.out, e.err = c.Env.ListDir(in) })
	return e.out, e.err
}

// sinkEnv is one record's Env: the shared cached Env for everything, its own buffers for output, so a
// worker never writes anything shared (N8). Out is stdout and stderr in the order written.
type sinkEnv struct {
	corpus.Env
	mu       sync.Mutex
	out, err strings.Builder
	both     strings.Builder
	code     int
}

func (s *sinkEnv) Write(in corpus.WriteIn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Stream == corpus.Stderr {
		s.err.WriteString(in.Text)
	} else {
		s.out.WriteString(in.Text)
	}
	s.both.WriteString(in.Text)
	return nil
}
