package corpus_test

import (
	"sync"
	"testing"

	"adrlint/corpus"
)

func TestIndexedPathNeedsAnExactObservation(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{Links: map[string]string{"/w/link": "/w/elsewhere"}})
	f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("-z"), Out: corpus.GitOut{Stdout: "src/file.go\x00conflict\x00conflict\x00both\x00link/a\x00:(glob)a\x00a*\x00a?\x00a[12]\x00a\\b\x00bad\ufffd\x00"}})
	f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("--others", "--exclude-standard", "-z"), Out: corpus.GitOut{Stdout: "other\x00both\x00"}})
	c := corpus.New(corpus.NewIn{Env: f, Root: "/w"})
	input := corpus.IndexedPathIn{Root: "/w", Path: "src/file.go"}
	if c.IndexedPath(input).Proven || len(f.GitCalls()) != 0 {
		t.Fatal("a single lookup must not trigger a scan")
	}

	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			if i%2 == 0 {
				c.Tracked()
			}
			if c.IndexedPath(corpus.IndexedPathIn{Root: "/w", Path: "other"}).Proven {
				t.Error("an untracked path was reported as indexed")
			}
		})
	}
	wg.Wait()
	if !c.IndexedPath(input).Proven || len(f.GitCalls()) != 2 {
		t.Fatalf("expected one listing, got %v", f.GitCalls())
	}
	if c.IndexedPath(corpus.IndexedPathIn{Root: "/other", Path: input.Path}).Proven {
		t.Error("another repository inherited the listing")
	}
	for _, rel := range []string{"src/File.go", "src", "other", "absent", "conflict", "both", "link/a", ":(glob)a", "a*", "a?", "a[12]", "a\\b", "bad\ufffd"} {
		if c.IndexedPath(corpus.IndexedPathIn{Root: "/w", Path: rel}).Proven {
			t.Errorf("%q needs the original Git query", rel)
		}
	}
}

func TestIndexedPathIncompleteListingsAndOverrides(t *testing.T) {
	for _, tc := range []struct {
		name, env, listing string
		code               int
	}{
		{"partial", "", "known", 0},
		{"empty name", "", "known\x00\x00", 0},
		{"others failed", "", "known\x00", 128},
		{"pathspec", "GIT_GLOB_PATHSPECS", "known\x00", 0},
		{"alternate index", "GIT_INDEX_FILE", "known\x00", 0},
		{"worktree", "GIT_WORK_TREE", "known\x00", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := corpus.NewFake(corpus.NewFakeIn{Env: map[string]string{tc.env: "1"}})
			f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("-z"), Out: corpus.GitOut{Stdout: tc.listing}})
			f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("--others", "--exclude-standard", "-z"), Out: corpus.GitOut{Code: tc.code}})
			c := corpus.New(corpus.NewIn{Env: f, Root: "/w"})
			c.Tracked()
			if c.IndexedPath(corpus.IndexedPathIn{Root: "/w", Path: "known"}).Proven {
				t.Fatal("inconclusive listing was used")
			}
		})
	}
}
