package lint

import (
	"encoding/json"
	"testing"

	"adrlint/corpus"
	"adrlint/report"
)

type survivalWrites struct {
	*corpus.Fake
	writes int
}

func (env *survivalWrites) AtomicWrite(in corpus.AtomicWriteIn) error {
	env.writes++
	return env.Fake.AtomicWrite(in)
}

func TestBatchWriterRetainsAdviceAcrossRecords(t *testing.T) {
	env := &survivalWrites{Fake: corpus.NewFake(corpus.NewFakeIn{Files: map[string]string{report.NoteName: `{"records":{}}`}})}
	env.ScriptGit(corpus.ScriptGitIn{Args: []string{"rev-parse", "--git-path", report.NoteName}, Out: corpus.GitOut{Stdout: report.NoteName}})
	sh := newShared(env)
	var notes []*survive
	for _, key := range []string{"first.md", "second.md", "first.md"} {
		notes = append(notes, &survive{Start: ".", Key: key, Advice: []string{"lock map was taken by relock"}})
	}
	sh.updateBatch(notes)
	if env.writes != 1 {
		t.Errorf("wrote the same advice file %d times, want one atomic update", env.writes)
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
