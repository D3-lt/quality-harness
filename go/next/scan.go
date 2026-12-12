package next

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"golang.org/x/text/unicode/norm"
)

// A scan belongs to exactly one --batch or corpus request. Each directory
// still discovers its own repository, including nested worktrees and
// submodules, and reads its files independently. Never reuse task verdicts.
type queryScan struct {
	owners  map[string]string
	tracked map[string]*trackedDirs
	lockEnv corpus.Env
}

func newQueryScan(env corpus.Env) *queryScan {
	// Moving git -C to the worktree root can change the meaning of repository
	// overrides or stop discovery at a different boundary.
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_CEILING_DIRECTORIES"} {
		if env.Getenv(corpus.GetenvIn{Name: name}).Set {
			return nil
		}
	}
	return &queryScan{owners: map[string]string{}, tracked: map[string]*trackedDirs{}, lockEnv: scanLockEnv(env)}
}

func (r *run) ownerRoot(dir string) string {
	if r.scan == nil {
		return r.gitRoot(dir)
	}
	// Cache only an exact owner directory. A task in a sub-repository can
	// belong to a record outside it.
	if root := r.scan.owners[dir]; root != "" {
		return root
	}
	root := r.gitRoot(dir)
	r.scan.owners[dir] = root
	return root
}

type trackedDirs struct {
	files  map[string][]string
	folded map[string]bool
	locks  []string
	world  checksio.World
}

func foldedDir(dir string) string { return strings.ToLower(norm.NFC.String(dir)) }

func (r *run) listed(dir string) (string, bool) {
	out, err := r.env.Git(corpus.GitIn{Dir: dir, Args: []string{"ls-files", "-z", "--", "."}})
	return out.Stdout, err == nil && out.Code == 0
}

// Git always uses slash-separated paths and a NUL terminator, even for
// names with tabs or newlines. Keep task names and potential lock files.
func (r *run) indexDirs(root string) *trackedDirs {
	if !r.exists(filepath.Join(root, ".git")) {
		return nil
	}
	raw, ok := r.listed(root)
	if !ok {
		return nil
	}
	dirs := &trackedDirs{files: map[string][]string{}, folded: map[string]bool{}}
	for raw != "" {
		item, rest, terminated := strings.Cut(raw, "\x00")
		if !terminated || item == "" {
			return nil
		}
		raw = rest
		if strings.HasSuffix(item, ".lock") {
			dirs.locks = append(dirs.locks, strings.Clone(item))
			continue
		}
		if pyLower(filepath.Ext(pastMD(item))) != ".md" {
			continue
		}
		dir, name := ".", item
		if i := strings.LastIndexByte(item, '/'); i >= 0 {
			dir, name = item[:i], item[i+1:]
		}
		// Avoid retaining the complete ls-files output for large repositories.
		dir = strings.Clone(dir)
		if _, ok := dirs.files[dir]; !ok {
			dirs.folded[foldedDir(dir)] = true
		}
		dirs.files[dir] = append(dirs.files[dir], strings.Clone(name))
	}
	return dirs
}

func (r *run) scannedNames(root, dir string) ([]string, bool) {
	// adr-next's wire paths use slashes, including on Windows.
	dir = filepath.FromSlash(dir)
	if r.scan == nil || root == "" || filepath.Clean(dir) != dir || !r.isDir(dir) {
		return nil, false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, false
	}
	real, err := r.env.Resolve(corpus.ResolveIn{Path: dir})
	// A symlink above the checkout (for example macOS's temporary
	// directory) preserves the index. A link into a nested worktree may
	// change which index Git uses, so re-check the physical directory.
	if err != nil || abs != real.Path && r.gitRoot(real.Path) != root {
		return nil, false
	}
	rel, err := filepath.Rel(root, real.Path)
	if err != nil || !filepath.IsLocal(rel) || strings.ContainsRune(rel, utf8.RuneError) {
		return nil, false
	}
	index, seen := r.scan.tracked[root]
	if !seen {
		index = r.indexDirs(root)
		r.scan.tracked[root] = index
	}
	// A failed repository-wide query cannot establish that the directory is
	// empty. Retry that directory, also for ambiguous case/Unicode aliases.
	if index == nil {
		return nil, false
	}
	key := filepath.ToSlash(rel)
	names, exact := index.files[key]
	if !exact && index.folded[foldedDir(key)] {
		return nil, false
	}
	// The batch dispatches frames serially. Attach the same root's content
	// memos before settle starts workers. Each lock file and test source is
	// still read through Env, and persistent lock answers use their own Corpus.
	if index.world.Run == nil {
		index.world = r.world(root)
		index.world.Corpus.ObserveIndex(corpus.ObserveIndexIn{Root: index.world.Root, Paths: index.locks})
		index.locks = nil
	} else {
		r.worldMu.Lock()
		r.worlds[root] = index.world
		r.worldMu.Unlock()
	}
	return names, true
}
