package checksio

import (
	"strings"
	"testing"

	"adrlint/corpus"
)

func TestLockListingTracksIndexChanges(t *testing.T) {
	const name = "locks/T1.lock"
	const body = "check@3\tgo test ./...\n"
	digest := sha256Hex(body)
	row := rowLock("red · test-lock-sha256:" + digest + " · test-lock-file:" + name)
	ls := []string{"-c", "core.quotePath=false", "ls-files", "-z"}
	others := []string{"-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z"}
	combined := []string{"ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", name}
	cached := []string{"ls-files", "-z", "--cached", "--", name}
	f := corpus.NewFake(corpus.NewFakeIn{Files: map[string]string{"/w/" + name: body}})
	w := World{Env: f, Root: "/w", Corpus: corpus.New(corpus.NewIn{Root: "/w", Env: f})}
	listed := corpus.GitOut{Stdout: name + "\x00"}
	f.ScriptGit(corpus.ScriptGitIn{Args: ls, Out: listed})
	f.ScriptGit(corpus.ScriptGitIn{Args: others})
	w.Corpus.Tracked()
	if m, problem, untracked := w.lockFromRow(row); m == nil || problem != "" || untracked || len(f.GitCalls()) != 2 {
		t.Fatalf("indexed lock: %v, %q, untracked=%v, calls=%v", m, problem, untracked, f.GitCalls())
	}
	changed := row
	changed.digest = sha256Hex("changed")
	if _, problem, _ := w.lockFromRow(changed); !strings.Contains(problem, "does not hash") {
		t.Fatalf("lock bytes not checked: %s", problem)
	}

	// Unstaging leaves the union of the two listings unchanged.
	f.ScriptGit(corpus.ScriptGitIn{Args: ls})
	f.ScriptGit(corpus.ScriptGitIn{Args: others, Out: listed})
	f.ScriptGit(corpus.ScriptGitIn{Args: combined, Out: listed})
	f.ScriptGit(corpus.ScriptGitIn{Args: cached})
	w.Corpus = corpus.New(corpus.NewIn{Root: "/w", Env: f})
	w.Corpus.Tracked()
	if m, problem, untracked := w.lockFromRow(row); m == nil || problem != "" || !untracked {
		t.Fatalf("unstaged lock: %v, %q, untracked=%v", m, problem, untracked)
	}
}

func TestLockListingWithoutFullScan(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{})
	w := World{Env: f, Root: "/w", Corpus: corpus.New(corpus.NewIn{Root: "/w", Env: f})}
	digest := sha256Hex("")
	row := rowLock("red · test-lock-sha256:" + digest + " · test-lock-file:missing.lock")
	args := []string{"ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "missing.lock"}
	for _, tc := range []struct {
		code int
		want string
	}{{0, "absent, or ignored"}, {128, "git could not list"}} {
		f.ScriptGit(corpus.ScriptGitIn{Args: args, Out: corpus.GitOut{Code: tc.code}})
		if _, problem, _ := w.lockFromRow(row); !strings.Contains(problem, tc.want) {
			t.Fatalf("code %d: %s", tc.code, problem)
		}
	}
	if calls := f.GitCalls(); len(calls) != 2 {
		t.Fatalf("single-task read triggered a full scan: %v", calls)
	}
}
