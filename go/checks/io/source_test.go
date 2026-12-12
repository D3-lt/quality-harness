package checksio

import (
	"adrlint/corpus"
	"adrlint/inputs"
	"strings"
	"testing"
)

func TestTestSourceRecordsReadsAndSeesEdits(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{Files: map[string]string{"repo/tests.go": "hello\r\n"}})
	w := World{Root: "repo", Run: NewRun()}
	for _, raw := range []string{"hello\r\n", "hello\r\n", "other\r", "\xff"} {
		if err := f.AtomicWrite(corpus.AtomicWriteIn{Path: "repo/tests.go", Data: []byte(raw)}); err != nil {
			t.Fatal(err)
		}
		// Two tasks can share a Run but have separate dependencies for their lock indexes.
		rec := inputs.NewRec(f)
		w.Env = rec
		got := w.readForLock("tests.go")
		if raw == "\xff" {
			if !got.Present || got.OK {
				t.Fatalf("invalid text: %+v", got)
			}
		} else if !got.OK || got.Text != universalNewlines(raw) {
			t.Fatalf("got %+v for %q", got, raw)
		}
		found := false
		for _, answer := range rec.Inputs() {
			if answer.ID.Kind == inputs.KindRead && answer.ID.Key == "repo/tests.go" {
				found = true
			}
		}
		if !found {
			t.Fatal("the current task did not record its source input")
		}
	}
}

type savedSource struct {
	corpus.Env
	data []byte
}

func (s savedSource) ReadFile(corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	return corpus.ReadFileOut{Data: s.data}, nil
}

func BenchmarkReadTestSource(b *testing.B) {
	src := strings.Repeat("func TestThing(t *testing.T) {}\n", 4096)
	w := World{Run: NewRun(), Env: savedSource{data: []byte(src)}}
	file := testFile{Abs: "repo/tests.go"}
	b.ReportAllocs()
	for b.Loop() {
		if body, ok := w.readTestSource(file); !ok || len(body) != len(src) {
			b.Fatal("changed source")
		}
	}
}
