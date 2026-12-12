package next

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
)

func TestScanIndexChangeBetweenFrames(t *testing.T) {
	for _, layout := range []string{"checkout", "gitfile", "alternate"} {
		t.Run(layout, func(t *testing.T) {
			root := scanRoot(t)
			if layout == "gitfile" {
				nested := filepath.Join(root, "nested")
				if err := os.Mkdir(nested, 0755); err != nil {
					t.Fatal(err)
				}
				scanGit(t, nested, "init", "-q", "--separate-git-dir", filepath.Join(root, "metadata"))
				root = nested
			}
			a := scanTask(t, root, "ADR-001")
			b := scanTask(t, root, "ADR-002")
			scanGit(t, root, "add", ".")
			in := MainIn{Env: corpus.Real{}}
			scan := newQueryScan(in.Env)
			if _, ok := batchQuery(in, a, scan); !ok {
				t.Fatal("first frame failed")
			}
			if layout == "alternate" {
				t.Setenv("GIT_INDEX_FILE", filepath.Join(root, "other-index"))
				if err := os.Remove(filepath.Join(b, "T2-absent.md")); err != nil {
					t.Fatal(err)
				}
			} else {
				scanGit(t, root, "rm", "-q", "-f", "--", "ADR-002/tasks/T2-absent.md")
			}
			got, ok := batchQuery(in, b, scan)
			if !ok {
				t.Fatal("second frame failed")
			}
			if strings.Contains(got.Stdout, "git lists T2-absent.md") {
				t.Error("removed task still reported as tracked and missing")
			}
			compareScanResult(t, 1, got, Main(MainIn{Env: in.Env, Args: []string{b, "--json"}}))
		})
	}
}

func TestScanIndexChangeDropsLockWorld(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001")
	const name = "test.lock"
	if err := os.WriteFile(filepath.Join(root, name), []byte("body"), 0644); err != nil {
		t.Fatal(err)
	}
	scanGit(t, root, "add", ".")
	r := newRun(corpus.Real{}, "")
	r.scan = newQueryScan(r.env)
	if _, ok := r.scannedNames(root, dir); !ok {
		t.Fatal("initial scan unavailable")
	}
	path := corpus.IndexedPathIn{Root: filepath.ToSlash(root), Path: name}
	if !r.world(root).Corpus.IndexedPath(path).Proven {
		t.Fatal("initial scan missed tracked lock")
	}
	scanGit(t, root, "rm", "-q", "-f", "--cached", "--", name)
	r.scannedNames(root, dir)
	if r.world(root).Corpus.IndexedPath(path).Proven {
		t.Fatal("unstaged lock still proven by the previous index")
	}
}

type replaceScanIndex struct {
	corpus.Real
	swap func()
}

func (e *replaceScanIndex) Git(in corpus.GitIn) (corpus.GitOut, error) {
	out, err := e.Real.Git(in)
	if err == nil && out.Code == 0 && in.Args[0] == "ls-files" && e.swap != nil {
		e.swap()
		e.swap = nil
	}
	return out, err
}

// A drive can report the same size, mode and timestamp for two different
// indexes. The first file ID must be captured before the Git query starts.
func TestScanIndexChangeDuringFirstListing(t *testing.T) {
	for _, part := range []string{"index", "gitfile"} {
		t.Run(part, func(t *testing.T) {
			base := scanRoot(t)
			repo := func(name, task string) (string, string) {
				root := filepath.Join(base, name)
				if err := os.Mkdir(root, 0755); err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(root, ".git")
				if part == "gitfile" {
					scanGit(t, root, "init", "-q", "--separate-git-dir", filepath.Join(base, "metadata-"+name))
				} else {
					scanGit(t, root, "init", "-q")
					file = filepath.Join(file, "index")
				}
				scanTask(t, root, "ADR-001")
				scanGit(t, root, "add", "ADR-001/tasks/"+task)
				return root, file
			}
			root, old := repo("old", "T1-active.md")
			_, replacement := repo("new", "T2-absent.md")
			before, err := os.Stat(old)
			if err != nil {
				t.Fatal(err)
			}
			env := &replaceScanIndex{swap: func() {
				if err := os.Rename(replacement, old); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(old, before.ModTime(), before.ModTime()); err != nil {
					t.Fatal(err)
				}
				after, err := os.Stat(old)
				if err != nil || after.Size() != before.Size() || after.Mode() != before.Mode() || !after.ModTime().Equal(before.ModTime()) {
					t.Fatal("replacement must have equal metadata")
				}
			}}
			if got := newRun(env, "").indexDirs(root); got != nil || env.swap != nil {
				t.Fatal("the initial listing must be discarded when its index is replaced")
			}
		})
	}
}
