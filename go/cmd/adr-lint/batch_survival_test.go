package main

import (
	"encoding/json"
	"testing"

	"adrlint/corpus"
	"adrlint/report"
)

func TestBatchWriterRetainsAdviceAcrossRecords(t *testing.T) {
	env := corpus.NewFake(corpus.NewFakeIn{Files: map[string]string{report.NoteName: `{"records":{}}`}})
	env.ScriptGit(corpus.ScriptGitIn{Args: []string{"rev-parse", "--git-path", report.NoteName}, Out: corpus.GitOut{Stdout: report.NoteName}})
	sh := newShared(env)
	for _, key := range []string{"first.md", "second.md", "first.md"} {
		cmd := command{Survive: &survive{Start: ".", Key: key, Advice: []string{"lock map was taken by relock"}}}
		finishQuiet(sh, &cmd, nil)
	}
	text, _ := env.File(report.NoteName)
	var note struct {
		Records map[string]map[string]struct{ Runs int }
	}
	if err := json.Unmarshal([]byte(text), &note); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]int{"first.md": 2, "second.md": 1} {
		id := report.AdviceIdentity(report.IdentityIn{Key: key, Message: "lock map was taken by relock"}).ID
		if got := note.Records[key][id].Runs; got != want {
			t.Errorf("%s survived %d runs, want %d", key, got, want)
		}
	}
}
