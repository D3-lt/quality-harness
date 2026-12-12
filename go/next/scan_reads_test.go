package next

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/inputs"
)

type scanReadCounter struct {
	corpus.Real
	mu    sync.Mutex
	calls map[string]int
}

func (e *scanReadCounter) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	e.mu.Lock()
	e.calls[filepath.FromSlash(in.Path)]++
	e.mu.Unlock()
	return e.Real.ReadFile(in)
}

func countingScan(t *testing.T) (*queryScan, *scanReads, *scanReadCounter) {
	t.Helper()
	scan := newQueryScan(corpus.Real{})
	if scan == nil {
		t.Fatal("repository overrides disable scan")
	}
	files, ok := scan.lockEnv.(*scanReads)
	if !ok {
		t.Fatal("no shared file reader")
	}
	log := &scanReadCounter{calls: map[string]int{}}
	files.Env = log
	// Fresh test files deliberately have no StatSig. Control only that
	// observation so the assertions exercise real reads without a time delay.
	files.sig = func(string) string { return "stable" }
	return scan, files, log
}

func TestScanReadsShareConfigurationSourcesAndLocks(t *testing.T) {
	root, task := lockRepo(t, true)
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, ".quality-harness.json")
	if err := os.WriteFile(config, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(task)
	want := Main(MainIn{Env: corpus.Real{}, Args: []string{dir, "--json"}})
	scan, _, log := countingScan(t)
	for i := range 5 {
		got, ok := batchQuery(MainIn{Env: corpus.Real{}}, dir, scan)
		if !ok {
			t.Fatal("query failed")
		}
		compareScanResult(t, i, got, want)
	}
	locks := 0
	for name, n := range log.calls {
		if strings.HasSuffix(name, ".lock") {
			locks += n
		}
	}
	code := filepath.Join(root, "internal", "cart", "cart_test.go")
	if log.calls[config] != 1 || log.calls[code] != 1 || locks != 1 {
		t.Fatalf("physical reads for five frames: config %d, test source %d, lock %d", log.calls[config], log.calls[code], locks)
	}
}

func TestScanReadsPreserveEveryLockInput(t *testing.T) {
	root := scanRoot(t)
	in := corpus.ReadFileIn{Path: filepath.Join(root, "source.go")}
	if err := os.WriteFile(in.Path, []byte("body"), 0644); err != nil {
		t.Fatal(err)
	}
	scan, _, log := countingScan(t)
	r := newRun(corpus.Real{}, "")
	r.scan = scan
	lr := &lockRoot{newSet: map[string][]inputs.Recorded{}}
	r.locks.roots = map[string]*lockRoot{root: lr}
	var wg sync.WaitGroup
	for _, task := range []string{"T1.md", "T2.md"} {
		wg.Go(func() {
			r.lockAnswer(lockFindings, root, task, "task", func(w checksio.World) []string {
				got, err := w.Env.ReadFile(in)
				if err != nil || string(got.Data) != "body" {
					t.Errorf("source read: %s %v", got.Data, err)
				}
				return nil
			})
		})
	}
	wg.Wait()
	if len(lr.fresh) != 2 || log.calls[in.Path] != 1 {
		t.Fatalf("entries %d, reads %d", len(lr.fresh), log.calls[in.Path])
	}
	for _, entry := range lr.fresh {
		asked := lr.newSet[entry.Group]
		if len(asked) != 1 || asked[0].ID != (inputs.ID{Kind: inputs.KindRead, Key: in.Path}) {
			t.Fatal("lock answer lost its source input")
		}
	}
	outer := inputs.NewRec(corpus.Real{})
	if newQueryScan(outer).lockEnv != outer {
		t.Fatal("a caller's own recorder must receive every read")
	}
}

func TestScanReadsInvalidateUnstableAndChangedFiles(t *testing.T) {
	root := scanRoot(t)
	in := corpus.ReadFileIn{Path: filepath.Join(root, ".quality-harness.json")}
	write := func(s string) {
		if err := os.WriteFile(in.Path, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("aa")
	_, reader, log := countingScan(t)
	read := func(want string) {
		t.Helper()
		got, err := reader.ReadFile(in)
		if err != nil || string(got.Data) != want {
			t.Fatalf("read %q, %v; want %q", got.Data, err, want)
		}
	}
	read("aa")
	write("bb")
	reader.sig = inputs.StatSig
	read("bb")
	write("cc")
	read("cc")
	reader.sig = func(string) string { return "changed" }
	read("cc")
	if log.calls[in.Path] != 4 {
		t.Fatalf("changed file read %d times", log.calls[in.Path])
	}
	write("dd")
	_, reader, log = countingScan(t)
	reader.sig = func(string) string { return "changed" }
	read("dd")
	if err := os.Remove(in.Path); err != nil {
		t.Fatal(err)
	}
	reader.sig = func(string) string { return "new" }
	if _, err := reader.ReadFile(in); !os.IsNotExist(err) {
		t.Fatalf("missing file: %v", err)
	}
	write("ee")
	read("ee")
	read("ee")
	if log.calls[in.Path] != 3 {
		t.Fatalf("failed read or stale bytes retained: %d reads", log.calls[in.Path])
	}
}
