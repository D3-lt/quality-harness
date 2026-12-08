package checksio

import (
	"path"
	"sync"

	"adrlint/corpus"
)

// Unlisted is UNLISTED_DIRECTORIES: the directories a basename walk could not list, said once each beside the verdict.
type Unlisted struct {
	mu   sync.Mutex
	dirs []string
}

// Add records a directory, once.
func (u *Unlisted) Add(dir string) {
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, d := range u.dirs {
		if d == dir {
			return
		}
	}
	u.dirs = append(u.dirs, dir)
}

// Dirs is the directories recorded, in the order they were found.
func (u *Unlisted) Dirs() []string {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.dirs...)
}

// walkNamed is record.walk(root, base, unlisted=...): every entry named like base under root, never entering a link,
// a directory whose listing failed noted in unlisted. Order is the stack walk's: sorted entries, depth first.
func (w World) walkNamed(base string, unlisted *Unlisted) []string {
	var hits []string
	stack := []string{w.Root}
	for len(stack) > 0 {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		ls, err := w.Env.ListDir(corpus.ListDirIn{Path: dir})
		if err != nil {
			unlisted.Add(dir)
			continue
		}
		realDir := dir
		if r, err := w.Env.Resolve(corpus.ResolveIn{Path: dir}); err == nil {
			realDir = r.Path
		}
		var below []string
		for _, e := range ls.Entries {
			child := path.Join(dir, e.Name)
			if ok, err := path.Match(base, e.Name); err == nil && ok {
				hits = append(hits, child)
			}
			if !e.IsDir {
				continue
			}
			// lstat: a link is never entered
			if r, err := w.Env.Resolve(corpus.ResolveIn{Path: child}); err != nil || r.Path != path.Join(realDir, e.Name) {
				continue
			}
			below = append(below, child)
		}
		for i := len(below) - 1; i >= 0; i-- {
			stack = append(stack, below[i])
		}
	}
	return hits
}
