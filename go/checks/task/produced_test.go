package task

import (
	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/report"
	"strings"
	"testing"
)

type symbolFiles struct {
	*corpus.Fake
	reads int
}

func (f *symbolFiles) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	f.reads++
	return f.Fake.ReadFile(in)
}

func TestProducedSymbolsSearchesOnlyAsFarAsNecessary(t *testing.T) {
	const listed = "a.bin\x00b.go\x00task.md\x00"
	const claim = "**Status:** done\n**Produces:** `BuildThing()`\n"
	for _, tc := range []struct {
		name, text, paths string
		files             map[string]string
		reads, advice     int
	}{
		{"no claim", "**Status:** done\n**Produces:** none", listed, map[string]string{"repo/a.bin": "data"}, 0, 0},
		{"listed task already contains symbol", claim, listed, map[string]string{"repo/task.md": claim, "repo/a.bin": "data", "repo/b.go": "more"}, 1, 0},
		{"unlisted task, binary first match", claim, "a.bin\x00b.go\x00", map[string]string{"repo/a.bin": "\xffBuildThing", "repo/b.go": "later"}, 1, 0},
		{"unlisted task, identifier split by file boundary", claim, "a.bin\x00b.go\x00", map[string]string{"repo/a.bin": "Build", "repo/b.go": "Thing"}, 2, 1},
		{"oversize and unreadable files cannot prove absence", claim, listed, map[string]string{"repo/b.go": strings.Repeat("x", 4_000_000)}, 0, 0},
		{"unlisted file is not evidence", claim, "b.go\x00", map[string]string{"repo/task.md": claim, "repo/b.go": "no match"}, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &symbolFiles{Fake: corpus.NewFake(corpus.NewFakeIn{Files: tc.files})}
			f.ScriptGit(corpus.ScriptGitIn{Args: []string{"-c", "core.quotePath=false", "ls-files", "-z"}, Out: corpus.GitOut{Stdout: tc.paths}})
			f.ScriptGit(corpus.ScriptGitIn{Args: []string{"-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z"}})
			w := checksio.World{Env: f, Root: "repo", Corpus: corpus.New(corpus.NewIn{Env: f, Root: "repo"})}
			findings := &report.Findings{}
			tasks := []checksio.Task{{ID: "T1", Path: "task.md", Text: tc.text}}
			CheckProducedSymbols(ProducedIn{Tasks: tasks, World: w, Errors: findings})
			if len(findings.Advice) != tc.advice || f.reads != tc.reads {
				t.Fatalf("got %d reads and %v, want %d reads and %d advisories", f.reads, findings.Advice, tc.reads, tc.advice)
			}
		})
	}
}
