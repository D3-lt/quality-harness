package main

import (
	"strings"
	"sync"

	"adrlint/corpus"
)

// cachedEnv is the file cache of a run: one read, stat and listing per path, shared by every record
// worker (docs/port/concurrency.md: read once, share read-only). Git, env and writes pass through.
type cachedEnv struct {
	corpus.Env
	mu    sync.Mutex
	reads map[string]*readEntry
	stats map[string]*statEntry
	lists map[string]*listEntry
	gits  map[string]*gitEntry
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
	return &cachedEnv{Env: inner, reads: map[string]*readEntry{}, stats: map[string]*statEntry{}, lists: map[string]*listEntry{}, gits: map[string]*gitEntry{}}
}

func (c *cachedEnv) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	c.mu.Lock()
	e := c.reads[in.Path]
	if e == nil {
		e = &readEntry{}
		c.reads[in.Path] = e
	}
	c.mu.Unlock()
	e.once.Do(func() { e.out, e.err = c.Env.ReadFile(in) })
	return e.out, e.err
}

func (c *cachedEnv) Stat(in corpus.StatIn) (corpus.StatOut, error) {
	c.mu.Lock()
	e := c.stats[in.Path]
	if e == nil {
		e = &statEntry{}
		c.stats[in.Path] = e
	}
	c.mu.Unlock()
	e.once.Do(func() { e.out, e.err = c.Env.Stat(in) })
	return e.out, e.err
}

func (c *cachedEnv) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	c.mu.Lock()
	e := c.lists[in.Path]
	if e == nil {
		e = &listEntry{}
		c.lists[in.Path] = e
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
