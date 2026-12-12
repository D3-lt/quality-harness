package inputs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"adrlint/corpus"
)

type batchGitLog struct {
	corpus.Real
	mu     sync.Mutex
	calls  []corpus.GitIn
	damage func(*corpus.GitOut)
}

func (l *batchGitLog) Git(in corpus.GitIn) (corpus.GitOut, error) {
	l.mu.Lock()
	l.calls = append(l.calls, in)
	l.mu.Unlock()
	out, err := l.Real.Git(in)
	if l.damage != nil && in.Args[0] == "cat-file" {
		l.damage(&out)
	}
	return out, err
}

func batchRepo(t *testing.T, n int) (root string, records []string, questions []corpus.GitIn) {
	t.Helper()
	root = t.TempDir()
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_CEILING_DIRECTORIES", "GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS"} {
		if _, ok := os.LookupEnv(key); ok {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for i := range n {
		stem := fmt.Sprintf("docs/adr/ADR-%03d-test [literal]", i)
		rel := stem + "/tasks/T1 sample.md"
		records = append(records, filepath.Join(root, filepath.FromSlash(stem+".md")))
		file := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(batchBody(i)), 0644); err != nil {
			t.Fatal(err)
		}
		questions = append(questions, corpus.GitIn{Dir: root, Args: []string{"show", "HEAD:" + rel}})
	}
	batchCommand(t, root, "init", "-q")
	batchCommit(t, root)
	return
}

func batchBody(i int) string {
	return fmt.Sprintf("# Task %d\n%s blob 1\nX\ncafé", i, strings.Repeat("a", 40))
}

func batchCommand(t *testing.T, root string, args ...string) {
	t.Helper()
	out, err := (corpus.Real{}).Git(corpus.GitIn{Dir: root, Args: args})
	if err != nil || out.Code != 0 {
		t.Fatalf("git %v returned %d, %v", args, out.Code, err)
	}
}

func batchCommit(t *testing.T, root string) {
	t.Helper()
	batchCommand(t, root, "add", "docs")
	batchCommand(t, root, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "fixture")
}

func TestBatchGitRecordsOnlyLogicalShows(t *testing.T) {
	root, paths, queries := batchRepo(t, 80)
	file := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(queries[0].Args[1], "HEAD:")))
	if err := os.WriteFile(file, []byte("edited\n"), 0644); err != nil {
		t.Fatal(err)
	}
	log := &batchGitLog{}
	rec := NewRec(NewBatchGit(log, paths))
	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Go(func() {
			out, err := rec.Git(q)
			if err != nil || out != (corpus.GitOut{Stdout: batchBody(i)}) {
				t.Errorf("record %d: unexpected HEAD answer, code %d, %v", i, out.Code, err)
			}
		})
	}
	wg.Wait()
	if n := len(log.calls); n == 0 || n > 8 {
		t.Fatalf("%d physical git calls for %d blobs", n, len(queries))
	}
	for _, call := range log.calls {
		if call.Args[0] == "show" {
			t.Fatal("fell back on an ordinary task")
		}
	}
	inputs := rec.Inputs()
	if len(inputs) != len(queries) {
		t.Fatalf("%d recorded questions, want %d", len(inputs), len(queries))
	}
	for i, v := range inputs {
		if v.ID != (ID{KindGit, gitKey(queries[i])}) || v.Val != ValGit(corpus.GitOut{Stdout: batchBody(i)}, nil) {
			t.Fatalf("recorded question or value differs at %d", i)
		}
	}
	batchCommit(t, root)
	got, err := NewBatchGit(log, paths).Git(queries[0])
	if err != nil || got != (corpus.GitOut{Stdout: "edited\n"}) {
		t.Fatalf("next batch missed new HEAD: %v, %v", got, err)
	}
}

func TestBatchGitFallsBackOnDamagedReply(t *testing.T) {
	_, paths, q := batchRepo(t, 2)
	for name, damage := range map[string]func(*corpus.GitOut){
		"truncated":  func(o *corpus.GitOut) { o.Stdout = strings.TrimSuffix(o.Stdout, "\n") },
		"extra":      func(o *corpus.GitOut) { o.Stdout += "extra\n" },
		"wrong body": func(o *corpus.GitOut) { o.Stdout = strings.Replace(o.Stdout, "Task 1", "Task 9", 1) },
		"failed":     func(o *corpus.GitOut) { o.Code = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			log := &batchGitLog{damage: damage}
			out, err := NewBatchGit(log, paths).Git(q[0])
			if err != nil || out != (corpus.GitOut{Stdout: batchBody(0)}) {
				t.Fatalf("bad fallback: %v, %v", out, err)
			}
			if len(log.calls) != 3 || log.calls[1].Args[0] != "cat-file" || log.calls[2].Args[0] != "show" {
				t.Fatalf("wanted complete rejection then ordinary show, got %d calls", len(log.calls))
			}
		})
	}
}

func TestBatchGitLeavesOtherQueriesAlone(t *testing.T) {
	root, paths, q := batchRepo(t, 2)
	log := &batchGitLog{}
	reader := NewBatchGit(log, paths[:1])
	for _, in := range []corpus.GitIn{
		q[1],
		{Dir: root, Args: []string{"show", strings.TrimSuffix(q[0].Args[1], " sample.md") + "\nHEAD:README.md"}},
		{Dir: root, Args: []string{"rev-parse", "HEAD"}},
	} {
		n := len(log.calls)
		got, err := reader.Git(in)
		want, why := log.Real.Git(in)
		if err != nil || why != nil || got != want || len(log.calls) != n+1 || gitKey(log.calls[n]) != gitKey(in) {
			t.Fatalf("unexpected handling of %q", in.Args)
		}
	}
	t.Setenv("GIT_LITERAL_PATHSPECS", "1")
	log.calls = nil
	got, err := NewBatchGit(log, paths).Git(q[0])
	if err != nil || got != (corpus.GitOut{Stdout: batchBody(0)}) || len(log.calls) != 1 || log.calls[0].Args[0] != "show" {
		t.Fatalf("git override: %d calls, code %d, %v", len(log.calls), got.Code, err)
	}
}

func TestBatchGitProtocol(t *testing.T) {
	for _, rel := range []string{"tasks/../T.md", "tasks/T\x00x.md", "tasks/T\x01x.md", "tasks/T\nHEAD:x.md"} {
		if taskPath(rel) {
			t.Fatalf("unsafe task path %q", rel)
		}
	}
	// The production reader supports repositories using either hash algorithm.
	oid := Sum256("blob 0\x00")
	want := []taskBlob{{"tasks/T.md", oid, 0}}
	frame := oid + " blob 0\n\n"
	if body, ok := taskAnswers(want, frame)["tasks/T.md"]; !ok || body != "" {
		t.Fatal("empty SHA-256 blob lost")
	}
	if taskAnswers(append(want, want...), frame+frame) != nil {
		t.Fatal("accepted duplicate path")
	}
}
