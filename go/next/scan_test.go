package next

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"adrlint/corpus"
)

// Count actual queries. The cost of the same Git calls varies widely across hosts.
type countedScan struct {
	corpus.Real
	mu                sync.Mutex
	listings, parents map[string]int
	refuseRoot        string
}

func (e *countedScan) Git(in corpus.GitIn) (corpus.GitOut, error) {
	if len(in.Args) > 0 && in.Args[0] == "ls-files" {
		e.mu.Lock()
		e.listings[filepath.FromSlash(in.Dir)]++
		e.mu.Unlock()
		if filepath.FromSlash(in.Dir) == e.refuseRoot {
			return corpus.GitOut{Code: 128}, nil
		}
	}
	return e.Real.Git(in)
}
func (e *countedScan) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	e.mu.Lock()
	e.parents[filepath.FromSlash(in.Path)]++
	e.mu.Unlock()
	return e.Real.ListDir(in)
}
func scanGit(t *testing.T, root string, args ...string) {
	t.Helper()
	got, err := (corpus.Real{}).Git(corpus.GitIn{Dir: root, Args: args})
	if err != nil || got.Code != 0 {
		t.Fatalf("git %q: %+v %v", args, got, err)
	}
}

func scanRoot(t *testing.T) string {
	t.Helper()
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_CEILING_DIRECTORIES"} {
		if _, ok := os.LookupEnv(key); ok {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("QH_ADR_LINT_INDEX", "off")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	scanGit(t, root, "init", "-q")
	return root
}

func scanTask(t *testing.T, base, name string) string {
	t.Helper()
	dir := filepath.Join(base, name, "tasks")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for p, body := range map[string]string{
		filepath.Join(base, name+".md"):    "# ADR-001: Gate\n\n**Status:** Accepted\n",
		filepath.Join(dir, "T1-active.md"): "# T1: Test\n\n## Goal\nCheck\n",
		filepath.Join(dir, "T2-absent.md"): "# T2: Second\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func scanBatch(t *testing.T, env corpus.Env, dirs []string) []MainOut {
	t.Helper()
	input, err := json.Marshal(dirs)
	if err != nil {
		t.Fatal(err)
	}
	reply := Main(MainIn{Env: env, Args: []string{"--batch"}, Stdin: strings.NewReader(string(input))})
	if reply.Code != 0 {
		t.Fatal(reply.Stderr)
	}
	var out []MainOut
	for line := range strings.SplitSeq(strings.TrimSuffix(reply.Stdout, "\n"), "\n") {
		var f struct {
			I, Status           int
			Dir, Stdout, Stderr string
		}
		if err := json.Unmarshal([]byte(line), &f); err != nil || f.I != len(out) || f.I >= len(dirs) || f.Dir != dirs[f.I] {
			t.Fatalf("unexpected frame %d: %.120q: %v", len(out), line, err)
		}
		out = append(out, MainOut{Stdout: f.Stdout, Stderr: f.Stderr, Code: f.Status})
	}
	if len(out) != len(dirs) {
		t.Fatalf("answered %d of %d", len(out), len(dirs))
	}
	return out
}

func compareScanResult(t *testing.T, i int, got, want MainOut) {
	t.Helper()
	if got.Code != want.Code {
		t.Fatalf("directory %d: exit %d, want %d", i, got.Code, want.Code)
	}
	for _, pair := range [][2]string{{got.Stdout, want.Stdout}, {got.Stderr, want.Stderr}} {
		a, b := pair[0], pair[1]
		if a != b {
			n := 0
			for n < len(a) && n < len(b) && a[n] == b[n] {
				n++
			}
			t.Fatalf("directory %d differs at byte %d: %.100q, want %.100q", i, n, a[n:], b[n:])
		}
	}
}

func TestScanBatchQueriesEachRepositoryOnce(t *testing.T) {
	root := scanRoot(t)
	docs := filepath.Join(root, "docs")
	var dirs []string
	for i := 1; i <= 128; i++ {
		dirs = append(dirs, scanTask(t, docs, fmt.Sprintf("ADR-%03d-example [x]", i)))
	}
	scanGit(t, root, "add", "docs")
	nested := filepath.Join(root, "nested")
	if err := os.MkdirAll(nested, 0755); err != nil {
		t.Fatal(err)
	}
	scanGit(t, nested, "init", "-q", "--separate-git-dir", filepath.Join(root, "nested-git"))
	dirs = append(dirs, scanTask(t, nested, "ADR-001-nested"))
	scanGit(t, nested, "add", ".")
	for _, dir := range []string{dirs[0], dirs[len(dirs)-1]} {
		if err := os.Remove(filepath.Join(dir, "T2-absent.md")); err != nil {
			t.Fatal(err)
		}
	}
	env := &countedScan{listings: map[string]int{}, parents: map[string]int{}}
	got := scanBatch(t, env, dirs)
	if len(env.listings) != 2 || env.listings[root] != 1 || env.listings[nested] != 1 || env.parents[docs] != 0 || env.parents[dirs[0]] != 1 {
		t.Fatalf("git listing directories: %d (root %d, nested %d), owner scans: %d, task scans: %d", len(env.listings), env.listings[root], env.listings[nested], env.parents[docs], env.parents[dirs[0]])
	}
	for _, i := range []int{0, 1, len(dirs) - 1} {
		single := Main(MainIn{Env: corpus.Real{}, Args: []string{dirs[i], "--json"}})
		compareScanResult(t, i, got[i], single)
		if strings.Contains(got[i].Stdout, "git lists T2-absent.md") != (i != 1) {
			t.Fatalf("directory %d: incorrect absent task state", i)
		}
	}
	// Reuse the same env, but the next Main call must read the updated index.
	scanGit(t, root, "add", "-u", "docs")
	again := scanBatch(t, env, dirs[:2])
	if strings.Contains(again[0].Stdout, "git lists") || env.listings[root] != 2 {
		t.Fatalf("stale index after removing T2, root listings %d", env.listings[root])
	}
}

func TestScanFallbackKeepsIndependentAnswers(t *testing.T) {
	root := scanRoot(t)
	dirs := []string{scanTask(t, root, "ADR-001"), scanTask(t, root, "ADR-002")}
	if err := os.Rename(filepath.Join(root, "ADR-001.md"), filepath.Join(root, "ADR-001-summary.md")); err != nil {
		t.Fatal(err)
	}
	scanGit(t, root, "add", ".")
	if err := os.Remove(filepath.Join(dirs[0], "T2-absent.md")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(root, "alias")
		if err := os.Symlink(dirs[0], link); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, link)
	}
	var want []MainOut
	for _, dir := range dirs {
		want = append(want, Main(MainIn{Env: corpus.Real{}, Args: []string{dir, "--json"}}))
	}
	if !strings.Contains(want[0].Stdout, `"status": "Accepted"`) {
		t.Fatalf("owner fallback fixture: %.120s", want[0].Stdout)
	}
	for _, failed := range []string{"", root} {
		env := &countedScan{refuseRoot: failed, listings: map[string]int{}, parents: map[string]int{}}
		got := scanBatch(t, env, dirs)
		for i := range want {
			compareScanResult(t, i, got[i], want[i])
		}
		if env.listings[root] != 1 || failed != "" && env.listings[dirs[0]] != 1 {
			t.Fatalf("fallback=%t, root listings %d, first task directory listings %d", failed != "", env.listings[root], env.listings[dirs[0]])
		}
	}
}

func TestScanThroughRepositorySymlink(t *testing.T) {
	root := scanRoot(t)
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("requires directory symlinks")
		}
		t.Fatal(err)
	}
	dirs := []string{scanTask(t, link, "ADR-001"), scanTask(t, link, "ADR-002")}
	scanGit(t, root, "add", ".")
	if err := os.Remove(filepath.Join(dirs[0], "T2-absent.md")); err != nil {
		t.Fatal(err)
	}
	env := &countedScan{listings: map[string]int{}, parents: map[string]int{}}
	got := scanBatch(t, env, dirs)
	for i, dir := range dirs {
		compareScanResult(t, i, got[i], Main(MainIn{Env: corpus.Real{}, Args: []string{dir, "--json"}}))
	}
	if len(env.listings) != 1 || env.listings[root] != 1 {
		t.Errorf("want one Git listing through the repository link, got %v", env.listings)
	}
}

func TestScanObjectFormatOnlyForAmbiguousRows(t *testing.T) {
	for _, format := range []string{"sha1", "sha256", ""} {
		env := corpus.NewFake(corpus.NewFakeIn{})
		env.ScriptGit(corpus.ScriptGitIn{Args: []string{"rev-parse", "--show-object-format"}, Out: corpus.GitOut{Stdout: format}})
		r := newRun(env, "")
		row := func(n int) string { return "- 2026-03-05 · " + strings.Repeat("a", n) + "* · exit 0" }
		if !r.shaFits("", "repo") || !r.shaFits(row(40), "repo") || len(env.GitCalls()) != 0 {
			t.Errorf("unambiguous rows asked Git in %s", format)
		}
		if r.shaFits(row(64), "repo") != (format != "sha1") || len(env.GitCalls()) != 1 {
			t.Errorf("64-character row in %s, git=%v", format, env.GitCalls())
		}
	}
}
