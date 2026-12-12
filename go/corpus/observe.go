package corpus

import "path/filepath"

// ObserveIndexIn holds a subset of a successful, complete, root-relative
// ls-files -z listing. Preserve every occurrence, including conflict stages.
type ObserveIndexIn struct {
	Root  string
	Paths []string
}

// ObserveIndex lets IndexedPath reuse positive observations from a reader
// that needs only the Git index. Tracked still performs its full query.
func (c *Corpus) ObserveIndex(in ObserveIndexIn) {
	if c == nil || in.Root == "" || filepath.ToSlash(c.root) != in.Root || len(in.Paths) == 0 || !c.standardGitPaths() {
		return
	}
	list := &listedPaths{all: make(map[string]struct{}, len(in.Paths)), uncertain: map[string]struct{}{}}
	for _, name := range in.Paths {
		if _, seen := list.all[name]; seen {
			list.uncertain[name] = struct{}{}
		}
		list.all[name] = struct{}{}
	}
	c.index.CompareAndSwap(nil, list)
}
