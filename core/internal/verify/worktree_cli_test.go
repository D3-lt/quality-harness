package verify

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func worktreeRun(t *testing.T, want int, args ...string) string {
	t.Helper()
	var output, diagnostic bytes.Buffer
	if got := worktreeRunCLI(args, &output, &diagnostic); got != want {
		t.Fatalf("worktree %v exit %d (want %d): %s %s", args, got, want, output.String(), diagnostic.String())
	}
	return output.String()
}

func TestWorktreeCLI(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	pid := strconv.Itoa(os.Getpid())
	require(t, worktreeRun(t, 0, "alive", pid), `"alive":true`)
	if got := worktreeRun(t, 2, "alive", "1.5"); got != "" {
		t.Fatal(got)
	}
	require(t, worktreeRun(t, 2, "build", dir), "not a git repository")
	put(t, ".gitattributes", "*.txt text eol=lf\n")
	put(t, "one.txt", "first\n")
	put(t, "gone.txt", "delete me\n")
	repo(t)
	put(t, "one.txt", "second\r\n")
	if err := os.Remove("gone.txt"); err != nil {
		t.Fatal(err)
	}
	put(t, "new.txt", "new\n")
	put(t, "lock", "local\n")
	out := worktreeRun(t, 0, "build", dir, "--owner", pid, "--exclude", filepath.Join(dir, "lock"))
	var answer struct {
		ID, Tree          string
		BuiltMs, Overlaid int
	}
	if err := json.Unmarshal([]byte(out), &answer); err != nil || answer.ID == "" || answer.Tree == "" || answer.Overlaid < 1 {
		t.Fatalf("%s %v", out, err)
	}
	if got := read(t, filepath.Join(answer.Tree, "one.txt")); got != "second\r\n" {
		t.Fatalf("overlaid file: %q", got)
	}
	if got := read(t, filepath.Join(answer.Tree, "new.txt")); got != "new\n" {
		t.Fatalf("untracked file: %q", got)
	}
	for _, name := range []string{"gone.txt", "lock"} {
		if _, err := os.Stat(filepath.Join(answer.Tree, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	worktreeRun(t, 0, "add-owned", answer.ID, "--child", pid, "--pid", pid, "--group", pid)
	var owner treeOwner
	if err := json.Unmarshal([]byte(read(t, filepath.Join(answer.ID, "owner.json"))), &owner); err != nil || owner.Child != os.Getpid() || owner.Parent != os.Getpid() || len(owner.Groups) != 1 || len(owner.PIDs) != 1 {
		t.Fatalf("%#v %v", owner, err)
	}
	if output := worktreeRun(t, 0, "sweep", dir); output != "" {
		t.Fatal(output)
	}
	worktreeRun(t, 0, "remove", answer.ID)
	if _, err := os.Stat(answer.ID); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if list, err := treeGit(dir, "worktree", "list", "--porcelain"); err != nil || strings.Count(list, "worktree ") != 1 {
		t.Fatalf("%s %v", list, err)
	}
	worktreeRun(t, 2, "remove", dir)
	if read(t, "lock") != "local\n" {
		t.Fatal("the checkout changed")
	}
}
