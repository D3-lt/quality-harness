package hooks

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// A large diff must not turn a single archive preflight into one Git walk per file.
func TestHistoryChunks(t *testing.T) {
	t.Setenv("QUALITY_HARNESS_HISTORY_BASES", "tip base")
	var files []historyTarget
	for i := range 900 {
		name := fmt.Sprintf("src/feature %03d/changed.go", i)
		files = append(files, historyTarget{file: name, own: name, candidates: []string{name + "/README.md", "src/README.md"}})
	}
	calls := 0
	answers := map[string]*historyAnswer{}
	git := func(args []string, _ string) (string, bool) {
		calls++
		if args[0] != "ls-tree" || utf16Len(strings.Join(args, " ")) > 16200 {
			t.Fatalf("invalid request %q", args)
		}
		var tree strings.Builder
		for _, name := range args[6:] {
			if args[4] == "base" && strings.HasSuffix(name, ".go") {
				fmt.Fprintf(&tree, "100644 blob abcd\t%s\x00", name)
			}
		}
		return tree.String(), true
	}
	lookupHistory("root", files, git, answers)
	if calls <= 2 || calls >= 20 || len(answers) != len(files) {
		t.Fatalf("%d Git calls, %d of %d answers", calls, len(answers), len(files))
	}
	for _, f := range files {
		if a := answers[f.file]; a == nil || a.wasFile == nil || !*a.wasFile {
			t.Fatalf("missed %s at base", f.file)
		}
	}
	clear(answers)
	calls = 0
	lookupHistory("root", files, func(args []string, input string) (string, bool) {
		if calls == 2 {
			return "", false
		}
		return git(args, input)
	}, answers)
	if calls != 2 || len(answers) != 0 {
		t.Fatal("partially read tree yielded a verdict")
	}
}

func TestShellBatchCancellation(t *testing.T) {
	if os.Getenv("QH_TEST_BATCH_CHILD") == "yes" {
		time.Sleep(10 * time.Second)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	result := shkRunLimited(ctx, exe, []string{"-test.run=^TestShellBatchCancellation$"}, "", 8*time.Second, append(os.Environ(), "QH_TEST_BATCH_CHILD=yes"), artifactOutputLimit)
	if result.err != context.DeadlineExceeded || result.status == 0 || result.timedOut || result.cleanupUnconfirmed || time.Since(start) > 4*time.Second {
		t.Fatalf("interrupted checker: %+v", result)
	}
}
