package verify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/D3-lt/quality-harness/core/hooks"
)

func TestIsolatedMutation(t *testing.T) {
	path := fixture(t, "[ -f untracked ] && [ -f tracked ] && [ ! -f removed ] || exit 3\nprintf x >> artifact\ngrep -q '^clean' tracked")
	put(t, "tracked", "old\n")
	put(t, "removed", "gone")
	repo(t)
	put(t, "tracked", "clean\r\n")
	put(t, "untracked", "new")
	if err := os.Remove("removed"); err != nil {
		t.Fatal(err)
	}
	before := read(t, "tracked")
	output := invoke(t, 0, path, "--mutant", "tracked", "--from", "clean", "--to", "dirty", "--why", "tests check content", "--covers", "target", "--steps", "S1")
	require(t, strings.Split(output, "\n")[0], "isolated in")
	require(t, read(t, path), "mutant killed · exit 1", " · covers:target", " · exit 0 · ", " · steps:S1")
	if read(t, "tracked") != before {
		t.Fatal("mutation escaped worktree")
	}
	if _, err := os.Stat("artifact"); !os.IsNotExist(err) {
		t.Fatal("fence side effect in checkout")
	}
	if listing := gitSays(".", "worktree", "list", "--porcelain"); strings.Count(listing, "worktree ") != 1 {
		t.Fatalf("worktree leak: %s", listing)
	}
}

func TestInPlaceAndCleanup(t *testing.T) {
	path := fixture(t, "[ ! -f absent ] || exit 3\n[ \"$(cat generated)\" = clean ] || exit 4\ncat source > generated\ntouch absent\ngrep -q good generated")
	put(t, "source", "good\r\n")
	put(t, "generated", "clean")
	args := []string{path, "--cwd", ".", "--mutant", "source", "--from", "good", "--to", "bad", "--why", "regeneration", "--also-restore", "generated", "--also-restore", "absent"}
	require(t, invoke(t, 0, args...), "in place:", "MUTANT APPLIED", "mutant killed")
	if read(t, "source") != "good\r\n" || read(t, "generated") != "clean" {
		t.Fatal("entry bytes lost")
	}
	for _, name := range []string{"absent", journalPath(".")} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("left %s", name)
		}
	}
	before := read(t, path)
	require(t, invoke(t, 2, append(args, "--also-restore", "source")...), "repeats the --mutant target")
	if read(t, path) != before {
		t.Fatal("wrote evidence despite a rejected output")
	}
}

func TestMutantRefusalsAndSurvivors(t *testing.T) {
	path := fixture(t, "true")
	put(t, "a.py", "# note\nVALUE = 1\n")
	args := []string{path, "--cwd", ".", "--mutant", "a.py", "--why", "threshold"}
	for _, c := range []struct{ old, to, reason string }{
		{"note", "note", "DID NOTHING"}, {"no such line", "one", "DID NOT APPLY"}, {" ", "x", "NOT UNIQUE"}, {"# note", "# updated", "COMMENT-ONLY"}, {"VALUE = 1", "VALUE = = ", "does not parse"},
	} {
		require(t, invoke(t, 2, append(args, "--from", c.old, "--to", c.to)...), c.reason)
		if read(t, path) != taskText("true") || read(t, "a.py") != "# note\nVALUE = 1\n" {
			t.Fatalf("refusal changed task or target: %+v", c)
		}
	}
	require(t, invoke(t, 1, append(args, "--from", "VALUE = 1", "--to", "VALUE = 2")...), "mutant survived", "NOT evidence")
	put(t, path, taskText("exit 3"))
	require(t, invoke(t, 1, append(args, "--from", "VALUE = 1", "--to", "VALUE = 2")...), "UNPROVEN", " · exit 3 · ")
	if strings.Contains(read(t, path), "mutant killed") {
		t.Fatal("baseline failure counted as a kill")
	}
}

func TestVersionedAndLegacyRecovery(t *testing.T) {
	fixture(t, "true")
	root := resolved(".")
	target := filepath.Join(root, "target")
	output := filepath.Join(root, "generated")
	put(t, target, "bad")
	put(t, output, "unknown")
	path := journalPath(root)
	tx := transaction{Version: 2, Phase: "mutant", Dir: root, Members: []member{
		{Role: "target", Path: target, Existed: boolPtr(true), Original: []byte("good"), Mutated: []byte("bad")},
		{Role: "secondary", Path: output, Existed: boolPtr(false)},
	}}
	save := func(v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		put(t, path, string(raw))
	}
	save(tx)
	require(t, invoke(t, 2, "--restore"), "UNRESOLVED mutant journal recovery", "generated")
	if read(t, target) != "good" || read(t, output) != "unknown" || read(t, path) == "" {
		t.Fatal("uncertain state overwritten")
	}
	if err := os.Remove(output); err != nil {
		t.Fatal(err)
	}
	require(t, invoke(t, 0, "--restore"), "RESTORED transaction")
	put(t, target, "bad")
	save(map[string]any{"file": "target", "original": []byte("good"), "mutated": []byte("bad")})
	require(t, invoke(t, 0, "--restore"), "RESTORED")
	if read(t, target) != "good" {
		t.Fatal("legacy recovery failed")
	}
	put(t, path, "{")
	require(t, invoke(t, 2, "--restore"), "corrupt mutant journal retained")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, output); err != nil {
			t.Fatal(err)
		}
		save(tx)
		require(t, invoke(t, 2, "--restore"), "crosses a symlink")
	}
}

func TestPlanAndInverse(t *testing.T) {
	path := fixture(t, "grep -q ALPHA source")
	put(t, "source", "alpha\nbeta\ngamma\n")
	put(t, path, read(t, path)+"\n## Invariants\n- `ALPHA` stays.\n- `GAMMA` stays.\n- `unknown`.\n")
	repo(t)
	put(t, "source", "ALPHA\nbeta\nGAMMA\n")
	put(t, "change.plan", "@@ source 1 replace\nALPHA\n@@ source /^gamma$/ replace\nGAMMA\n")
	out := invoke(t, 1, path, "--inverse", "change.plan")
	require(t, out, "killed       source 1 replace", "survived     source /^gamma$/ replace")
	require(t, invoke(t, 1, path, "--break-invariants", "change.plan"), "guarded      `ALPHA`", "unguarded    `GAMMA`", "unread       `unknown`")
	if read(t, "source") != "ALPHA\nbeta\nGAMMA\n" {
		t.Fatal("inverse changed checkout")
	}
	put(t, "change.plan", "@@ source 3 replace\nmissing\n")
	require(t, invoke(t, 2, path, "--inverse", "change.plan"), "not landed")
	put(t, "change.plan", "@@ source 1 replace\nx\n@@ source /does-not-match/ delete\n")
	before := read(t, path)
	require(t, invoke(t, 2, path, "--mutant-plan", "change.plan", "--why", "test"), "matched 0 lines")
	if read(t, path) != before {
		t.Fatal("rejected plan wrote evidence")
	}
}

func TestPlanRanges(t *testing.T) {
	fixture(t, "true")
	put(t, "a", "a\r\nb\r\nc\r\nd\r\n")
	put(t, "b", "z")
	edits, lines, err := planEdits(resolved("."), "@@ a 1 delete\n@@ a 2 insert-after\ntwo\n@@ a 3-4 replace\nxyz\n@@ b /z/ insert-before\ny\n")
	if err != nil || len(lines) != 4 || len(edits) != 2 {
		t.Fatalf("%v %v %v", edits, lines, err)
	}
	if string(edits[0].mutated) != "b\r\ntwo\r\nxyz\r\n" || string(edits[1].mutated) != "y\nz" {
		t.Fatal(edits)
	}
	for _, bad := range []string{"@@ a /./ delete", "@@ ../a 1 delete", "@@ a 1-3 delete\n@@ a 2 replace\nhello", "@@ a 2 replace sha=abc\nhello"} {
		if _, _, err := planEdits(resolved("."), bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
func TestVerdictAndPaths(t *testing.T) {
	for _, c := range []struct {
		code      int
		out, want string
	}{
		{0, "", "survived"}, {1, "1 failed", "killed"}, {1, "FAIL\tpkg [build failed]", "inconclusive"}, {1, "# SyntaxError: invalid", "inconclusive"}, {139, "", "inconclusive"}, {1, "[no tests to run]", "killed"}, {1, "Cannot connect to the Docker daemon", "inconclusive"},
	} {
		if got, _ := grade(hooks.ProcessResult{Code: c.code, Stdout: c.out, Ended: true}, "run", nil); got != c.want {
			t.Fatalf("%+v => %s", c, got)
		}
	}
	for _, s := range []string{`cat C:\Work\repo\x`, `cd /c/Work/Repo`, `--dir=c:/work/repo`} {
		if namesCheckout(s, []string{`C:\Work\repo`}, true) == "" {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"cat /other/work/repo/file", "cat /work/repo-sibling"} {
		if namesCheckout(s, []string{"/work/repo"}, false) != "" {
			t.Fatal(s)
		}
	}
}
