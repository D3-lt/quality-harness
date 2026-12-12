package lint

import (
	"adrlint/corpus"
	"os"
	"path/filepath"
	"testing"
)

type readsByPath struct {
	corpus.Real
	reads, stats, lists int
}

func (c *readsByPath) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	c.reads++
	return c.Real.ReadFile(in)
}
func (c *readsByPath) Stat(in corpus.StatIn) (corpus.StatOut, error) {
	c.stats++
	return c.Real.Stat(in)
}
func (c *readsByPath) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	c.lists++
	return c.Real.ListDir(in)
}

func TestLintSharesWorkingDirectoryAliases(t *testing.T) {
	t.Chdir(t.TempDir())
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("tasks", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("tasks/T1.md", []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	counter := &readsByPath{}
	cache := newCachedEnv(counter)
	for _, dir := range []string{"tasks", filepath.Join(here, "tasks")} {
		name := filepath.ToSlash(dir) + "/T1.md"
		out, err := cache.ReadFile(corpus.ReadFileIn{Path: name})
		if err != nil || string(out.Data) != "original" {
			t.Fatal(out, err)
		}
		if _, err := cache.Stat(corpus.StatIn{Path: name}); err != nil {
			t.Fatal(err)
		}
		if _, err := cache.ListDir(corpus.ListDirIn{Path: dir}); err != nil {
			t.Fatal(err)
		}
	}
	if counter.reads != 1 || counter.stats != 1 || counter.lists != 1 {
		t.Fatalf("reads %d, stats %d, listings %d", counter.reads, counter.stats, counter.lists)
	}
	// Cleaning through a missing directory (or symlink) changes what the OS sees.
	if _, err := cache.ReadFile(corpus.ReadFileIn{Path: "missing/../tasks/T1.md"}); err == nil && os.PathSeparator == '/' {
		t.Fatal("unreadable path reused ordinary file")
	}
	if counter.reads != 2 {
		t.Fatal("collapsed a path containing ..")
	}
	if err := os.WriteFile("tasks/T1.md", []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := newCachedEnv(counter).ReadFile(corpus.ReadFileIn{Path: "tasks/T1.md"})
	if err != nil || string(out.Data) != "modified" {
		t.Fatal(out, err)
	}
}
