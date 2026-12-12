package task

import (
	"testing"

	"adrlint/checks/io"
	"adrlint/corpus"
)

func TestIgnoredPathsReusesOnlyIndexedFiles(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{})
	ls := []string{"-c", "core.quotePath=false", "ls-files", "-z"}
	others := []string{"-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z"}
	ignore := []string{"-c", "core.quotePath=false", "check-ignore", "-v", "-z", "--stdin"}
	f.ScriptGit(corpus.ScriptGitIn{Args: ls, Out: corpus.GitOut{Stdout: "src/a.go\x00test.go\x00"}})
	f.ScriptGit(corpus.ScriptGitIn{Args: others, Out: corpus.GitOut{Stdout: "new.go\x00"}})
	w := checksio.World{Env: f, Root: "/w", Corpus: corpus.New(corpus.NewIn{Root: "/w", Env: f})}
	w.Corpus.Tracked()
	for range 300 {
		got, ok := ignoredPaths(w, []string{"src/a.go", "test.go"})
		if !ok || len(got) != 0 {
			t.Fatalf("tracked files: %v, %v", got, ok)
		}
	}
	if calls := f.GitCalls(); len(calls) != 2 {
		t.Fatalf("expected two full listings, got %d calls", len(calls))
	}
	f.ScriptGit(corpus.ScriptGitIn{Args: ignore, Out: corpus.GitOut{Stdout: ".gitignore\x001\x00*.log\x00run.log\x00"}})
	if got, ok := ignoredPaths(w, []string{"src/a.go", "run.log"}); !ok || got["run.log"] != "*.log" {
		t.Fatalf("mixed paths: %v, %v", got, ok)
	}
	f.ScriptGit(corpus.ScriptGitIn{Args: ignore, Out: corpus.GitOut{Stdout: ".gitignore\x002\x00!new.go\x00new.go\x00"}})
	if got, ok := ignoredPaths(w, []string{"new.go"}); !ok || got["new.go"] != "!new.go" {
		t.Fatalf("untracked negation: %v, %v", got, ok)
	}
	f.ScriptGit(corpus.ScriptGitIn{Args: ignore, Out: corpus.GitOut{Code: 128}})
	if _, ok := ignoredPaths(w, []string{"test.go", "unknown.go"}); ok {
		t.Fatal("a failed check must remain unknown")
	}
}
