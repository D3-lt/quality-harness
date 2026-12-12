package next

import (
	"path/filepath"
	"sync"

	"adrlint/corpus"
	"adrlint/inputs"
)

// One scan shares read-only bytes for lock checks. A task's own input
// recorder wraps this reader, so even a hit records the file it depends on.
type scanReads struct {
	corpus.Env
	sig   func(string) string
	mu    sync.Mutex
	files map[string]*scanRead
	bytes int
}

type scanRead struct {
	mu  sync.Mutex
	sig string
	out corpus.ReadFileOut
}

func scanLockEnv(env corpus.Env) corpus.Env {
	// StatSig describes the host filesystem. A caller's own Env may supply
	// different bytes or record questions, so always use it directly.
	switch env.(type) {
	case corpus.Real, *corpus.Real:
		return &scanReads{Env: env, sig: inputs.StatSig, files: map[string]*scanRead{}}
	}
	return env
}

func (s *scanReads) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	if !filepath.IsAbs(in.Path) {
		return s.Env.ReadFile(in)
	}
	s.mu.Lock()
	row := s.files[in.Path]
	if row == nil && len(s.files) < 2048 {
		row = &scanRead{}
		s.files[in.Path] = row
	}
	s.mu.Unlock()
	if row == nil {
		return s.Env.ReadFile(in)
	}

	// Serialize only readers of the same path. Never trust a recent change,
	// an unavailable signature, a failed read or a file that moved mid-read.
	row.mu.Lock()
	defer row.mu.Unlock()
	before := s.sig(in.Path)
	if before != "" && before == row.sig {
		return row.out, nil
	}
	row.sig, row.out = "", corpus.ReadFileOut{}
	out, err := s.Env.ReadFile(in)
	if err == nil && before != "" && len(out.Data) <= 1<<20 && s.sig(in.Path) == before {
		s.mu.Lock()
		if s.bytes+cap(out.Data) <= 16<<20 {
			s.bytes += cap(out.Data)
			row.sig, row.out = before, out
		}
		s.mu.Unlock()
	}
	return out, err
}
