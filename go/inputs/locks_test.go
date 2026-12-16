package inputs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
)

func lockName(n int) string {
	return fmt.Sprintf("docs/adr/locks/%064x.lock", n)
}

func lockListing(root, name string, others bool) ID {
	args := []string{"ls-files", "-z", "--cached"}
	if others {
		args = append(args, "--others", "--exclude-standard")
	}
	return ID{KindGit, gitKey(corpus.GitIn{Dir: root, Args: append(args, "--", name)})}
}

func lockFixture(t *testing.T, n int) string {
	t.Helper()
	root, _, _ := batchRepo(t, 1)
	if err := os.MkdirAll(filepath.Join(root, "docs", "adr", "locks"), 0755); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(lockName(i))), []byte("lock"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	batchCommit(t, root)
	return root
}

// Count real commands and verify the answers remain keyed by the original calls.
func TestAskLocksGroupsBySelector(t *testing.T) {
	root := lockFixture(t, 65)
	var ids []ID
	for i := range 65 {
		for _, others := range []bool{false, true} {
			ids = append(ids, lockListing(root, lockName(i), others))
		}
	}
	log := &batchGitLog{}
	plan := planLocks(log, ids)
	for _, id := range ids {
		_, args, _ := ParseGitKey(id.Key)
		want := ValGit(corpus.GitOut{Stdout: args[len(args)-1] + "\x00"}, nil)
		if got, ok := plan.get(id); !ok || ValGit(got, nil) != want {
			t.Fatalf("no exact answer for %q: %+v", args, got)
		}
	}
	if len(log.calls) != 2 {
		t.Fatalf("%d git processes for %d listings, want two", len(log.calls), len(ids))
	}
}

func TestAskLocksRevalidates(t *testing.T) {
	root := lockFixture(t, 2)
	first, second := lockName(0), lockName(1)
	file := filepath.Join(root, filepath.FromSlash(first))
	cached, combined := lockListing(root, first, false), lockListing(root, first, true)
	read := ID{KindRead, file}
	todo := map[ID]Recorded{}
	for _, id := range []ID{cached, combined, lockListing(root, second, false), lockListing(root, second, true), read} {
		todo[id] = Recorded{ID: id, Val: CurrentVal(id)}
	}
	check := func(label string, indexed, listed, sameBytes bool) {
		t.Helper()
		got := Ask(todo)
		for id, before := range todo {
			if got[id] != CurrentVal(id) {
				t.Fatalf("%s: batched and individual answers differ for %q", label, id)
			}
			same := true
			switch id {
			case cached:
				same = indexed
			case combined:
				same = listed
			case read:
				same = sameBytes
			}
			if (got[id] == before.Val) != same {
				t.Fatalf("%s: incorrect invalidation for %q", label, id)
			}
		}
	}
	check("initial", true, true, true)
	if err := os.WriteFile(file, []byte("edited"), 0644); err != nil {
		t.Fatal(err)
	}
	check("changed bytes", true, true, false)
	batchCommand(t, root, "rm", "-q", "--cached", "--", first)
	check("untracked", false, true, false)
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(first+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	check("ignored", false, false, false)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	check("missing", false, false, false)
}

func TestAskLocksRejectsAmbiguousReplies(t *testing.T) {
	root := t.TempDir()
	a, b := lockName(1), lockName(2)
	ids := []ID{lockListing(root, a, false), lockListing(root, b, false)}
	first := a + "\x00"
	for _, tc := range []struct {
		raw  string
		code int
	}{
		{first + b, 0}, {first + "\x00", 0}, {first + first, 0}, {first + b + "/nested\x00", 0},
		{first + lockName(3) + "\x00", 0}, {first, 1}, {"", -1},
	} {
		f := corpus.NewFake(corpus.NewFakeIn{})
		if tc.code >= 0 {
			f.ScriptGit(corpus.ScriptGitIn{Args: []string{"ls-files", "-z", "--cached", "--", a, b}, Out: corpus.GitOut{Stdout: tc.raw, Code: tc.code}})
		}
		plan := planLocks(f, ids)
		for _, id := range ids {
			if _, ok := plan.get(id); ok {
				t.Fatalf("trusted ambiguous reply %+v", tc)
			}
		}
		if len(f.GitCalls()) != 1 {
			t.Fatalf("expected one grouped attempt, got %v", f.GitCalls())
		}
	}
}

func TestAskLocksLeavesOtherQueriesAlone(t *testing.T) {
	root := t.TempDir()
	f := corpus.NewFake(corpus.NewFakeIn{})
	a, b := lockName(1), lockName(2)
	var ids []ID
	for _, name := range []string{a, b} {
		plain := lockListing(root, name, false)
		ids = append(ids, lockListing(".", name, false), ID{KindGit, plain.Key + "\x01stdin"}, ID{KindGit, strings.Replace(plain.Key, "--cached", "--stage", 1)})
		for _, rel := range []string{"../" + name, ":(icase)" + name, strings.Replace(name, "locks/", "locks/*", 1), strings.ReplaceAll(name, "/", "\\"), strings.ToUpper(name)} {
			ids = append(ids, lockListing(root, rel, false))
		}
	}
	ids = append(ids, lockListing(root, a, false), lockListing(t.TempDir(), b, false))
	if plan := planLocks(f, ids); len(plan) != 0 {
		t.Fatal("grouped unsupported selectors or separate roots")
	}
	for _, key := range []string{"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS", "GIT_INDEX_FILE"} {
		t.Setenv(key, "1")
		if plan := planLocks(corpus.Real{}, []ID{lockListing(root, a, true), lockListing(root, b, true)}); len(plan) != 0 {
			t.Errorf("grouped under %s", key)
		}
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

// The cold reader sits below each task's own recorder. Even a shared answer
// must leave every recorder with its exact individual question and result.
func TestLockBatchGitRecordsIndividualQueries(t *testing.T) {
	root := lockFixture(t, 2)
	paths := []string{lockName(0), lockName(1), "other.lock"}
	log := &batchGitLog{}
	env := NewLockBatchGit(log, root, paths)
	if len(log.calls) != 0 {
		t.Fatal("eager lock listing")
	}
	for _, others := range []bool{false, true} {
		for _, name := range paths[:2] {
			id := lockListing(root, name, others)
			_, args, _ := ParseGitKey(id.Key)
			rec := NewRec(env)
			got, err := rec.Git(corpus.GitIn{Dir: root, Args: args, Timeout: GitTimeout(args)})
			if err != nil || got != (corpus.GitOut{Stdout: name + "\x00"}) {
				t.Fatal(got, err)
			}
			seen := rec.Inputs()
			if len(seen) != 1 || seen[0].ID != id || seen[0].Val != ValGit(got, nil) {
				t.Fatalf("recorder saw %+v", seen)
			}
		}
	}
	if len(log.calls) != 2 {
		t.Fatalf("%d git processes, want two", len(log.calls))
	}

	// A subsequent run must see an index change even with the same inventory.
	batchCommand(t, root, "rm", "-q", "--cached", "--", paths[0])
	_, args, _ := ParseGitKey(lockListing(root, paths[0], false).Key)
	in := corpus.GitIn{Dir: root, Args: args, Timeout: GitTimeout(args)}
	got, err := NewLockBatchGit(log, root, paths).Git(in)
	if err != nil || got != (corpus.GitOut{}) || len(log.calls) != 4 || gitKey(log.calls[3]) != gitKey(in) {
		t.Fatalf("omitted name did not receive an independent query: %+v, %v, %d calls", got, err, len(log.calls))
	}
	t.Setenv("GIT_LITERAL_PATHSPECS", "1")
	_, err = NewLockBatchGit(log, root, paths).Git(in)
	if err != nil || len(log.calls) != 5 || gitKey(log.calls[4]) != gitKey(in) {
		t.Fatal("grouped with pathspec override")
	}
}
