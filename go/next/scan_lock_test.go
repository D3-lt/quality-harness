package next

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
)

type lockScanEnv struct {
	corpus.Real
	mu                   sync.Mutex
	root, mode           string
	full, limited, reads int
}

func (e *lockScanEnv) Git(in corpus.GitIn) (corpus.GitOut, error) {
	out, err := e.Real.Git(in)
	if !slices.Contains(in.Args, "ls-files") {
		return out, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if strings.HasSuffix(in.Args[len(in.Args)-1], ".lock") {
		e.limited++
	} else if filepath.FromSlash(in.Dir) == e.root && slices.Equal(in.Args, []string{"ls-files", "-z", "--", "."}) {
		e.full++
		switch e.mode {
		case "duplicate stage":
			out.Stdout += out.Stdout
		case "truncated":
			out.Stdout = strings.TrimSuffix(out.Stdout, "\x00")
		case "empty entry":
			out.Stdout += "\x00"
		case "failed":
			out.Code = 128
		}
	}
	return out, err
}

func (e *lockScanEnv) Getenv(in corpus.GetenvIn) corpus.GetenvOut {
	if e.mode == "pathspec override" && in.Name == "GIT_LITERAL_PATHSPECS" {
		return corpus.GetenvOut{Value: "1", Set: true}
	}
	return e.Real.Getenv(in)
}

func (e *lockScanEnv) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	if strings.HasSuffix(in.Path, ".lock") {
		e.mu.Lock()
		e.reads++
		e.mu.Unlock()
	}
	return e.Real.ReadFile(in)
}

func TestScanBatchLockListing(t *testing.T) {
	root, task := lockRepo(t, true)
	dir := filepath.Dir(task)
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	dirs := []string{dir, dir}
	single := func() MainOut { return Main(MainIn{Env: corpus.Real{}, Args: []string{dir, "--json"}}) }
	want := single()
	check := func(t *testing.T, mode string, reuse bool) {
		t.Helper()
		env := &lockScanEnv{root: root, mode: mode}
		frames := scanBatch(t, env, dirs)
		for i, frame := range frames {
			compareScanResult(t, i, frame, want)
		}
		if env.full != 1 || env.reads < len(dirs) || (env.limited == 0) != reuse {
			t.Fatalf("full listings %d, path-limited listings %d, lock reads %d, want index reuse %t", env.full, env.limited, env.reads, reuse)
		}
	}
	for _, mode := range []string{"indexed", "duplicate stage", "truncated", "empty entry", "failed", "pathspec override"} {
		t.Run(mode, func(t *testing.T) { check(t, mode, mode == "indexed") })
	}
	// The lock bytes and index are independent observations. Unstage the same
	// lock, then stage a damaged copy. Both must still match a single read.
	scanGit(t, root, "rm", "-q", "--cached", "-r", "docs/adr/locks")
	want = single()
	check(t, "unstaged", false)
	files, err := os.ReadDir(filepath.Join(root, "docs", "adr", "locks"))
	if err != nil || len(files) != 1 {
		t.Fatalf("lock fixture: %d files, %v", len(files), err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "adr", "locks", files[0].Name()), []byte("changed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	scanGit(t, root, "add", "docs/adr/locks")
	want = single()
	if !strings.Contains(want.Stdout, "does not hash") {
		t.Fatal("damaged lock was not checked")
	}
	check(t, "damaged", true)
}

func TestScanSharesWorldWithinRootOnly(t *testing.T) {
	env := corpus.Real{}
	root := scanRoot(t)
	a := scanTask(t, root, "ADR-001")
	b := scanTask(t, root, "ADR-002")
	scanGit(t, root, "add", ".")
	other := scanRoot(t)
	c := scanTask(t, other, "ADR-001")
	scanGit(t, other, "add", ".")
	scan := newQueryScan(env)
	queryWorld := func(root, dir string) checksio.World {
		r := newRun(env, "")
		r.scan = scan
		if _, ok := r.scannedNames(root, dir); !ok {
			t.Fatal("fixture directory not scanned")
		}
		return r.world(root)
	}
	first := queryWorld(root, a)
	if second := queryWorld(root, b); first.Run == nil || first.Run != second.Run || first.Corpus != second.Corpus {
		t.Fatal("same root rebuilt the checks' world")
	}
	if second := queryWorld(other, c); first.Run == second.Run || first.Corpus == second.Corpus {
		t.Fatal("different roots shared a world")
	}
	scan = newQueryScan(env)
	if second := queryWorld(root, a); first.Run == second.Run || first.Corpus == second.Corpus {
		t.Fatal("world outlived its batch")
	}
}
