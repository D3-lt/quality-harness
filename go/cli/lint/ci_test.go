package lint

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
)

func TestCIUsage(t *testing.T) {
	for _, args := range [][]string{nil, {""}, {"--advice-survival"}, {"--batch", "files"}, {"--lock-drift", "x", "y", "z"}, {"--help"}, {"--version"}, {"-h"}, {"-z"}, {"--bogus", "x"}, {"one", "two", "three"}} {
		if code := CI(args); code != 2 {
			t.Errorf("CI(%q) = %d, want usage", args, code)
		}
	}
}

// A missing input and a lint finding both have legacy status 1. Warm the
// actual shared index with the direct command before asking the CI adapter.
func TestCIIndexedVerdicts(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "root")
	for _, key := range []string{"HOME", "USERPROFILE", "QUALITY_HARNESS_STATE_DIR"} {
		t.Setenv(key, home)
	}
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(key, "GIT_") {
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("QH_ADR_LINT_INDEX", "on")
	t.Setenv("QH_ADR_LINT_INDEX_PROFILE", "on")
	t.Setenv("QH_ADR_LINT_INDEX_FILE", filepath.Join(home, "adr.index"))
	if err := os.CopyFS(filepath.Join(root, "ok"), os.DirFS("../../../tests/fixtures/ok")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	const bad = "ADR-002-bad.md"
	const missing = "ADR-003-absent.md"
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(bad, "# ADR-002: missing required sections\n")
	write("notes.md", "ordinary notes\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "--all"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "fixture"}} {
		if out, err := exec.CommandContext(t.Context(), "git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	for _, tc := range []struct {
		path string
		want int
	}{{bad, 1}, {missing, 4}} {
		args := []string{tc.path}
		if got := Single(args, io.Discard, io.Discard); got != 1 {
			t.Fatalf("legacy %s: %d", tc.path, got)
		}
		ix := openIndexed(corpus.Real{}, [][]string{args})
		if v, ok := ix.hit(args); !ok || v.Code != 1 {
			t.Fatalf("no indexed legacy status 1 for %s", tc.path)
		}
		if got := CI(args); got != tc.want {
			t.Errorf("warm CI %s = %d, want %d", tc.path, got, tc.want)
		}
	}
	write(missing, "# ADR-003: added after the miss\n")
	if got := CI([]string{missing}); got != 1 {
		t.Fatalf("stale missing-input result after creation: %d", got)
	}
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	if got := CI([]string{bad}); got != 4 {
		t.Fatalf("stale finding after removal: %d", got)
	}
	for _, args := range [][]string{{"ok"}, {"notes.md"}, {"ok/ADR-001-selftest.md", "missing-tasks"}} {
		if got := CI(args); got != 4 {
			t.Errorf("CI(%q) = %d, want could-not-run", args, got)
		}
	}
	if got := CI([]string{"ok/ADR-001-selftest.md", "ok/tasks", "--advice-survival"}); got != 0 {
		t.Errorf("valid explicit tasks: %d", got)
	}
}

type ciUnlistableTasks struct {
	corpus.Real
	listings int
}

func (e *ciUnlistableTasks) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	if filepath.Clean(in.Path) == "tasks" {
		e.listings++
		return corpus.ListDirOut{}, os.ErrPermission
	}
	return e.Real.ListDir(in)
}

func TestCIInlineTaskListingError(t *testing.T) {
	t.Chdir(t.TempDir())
	const record = "ADR-001-control.md"
	if err := os.WriteFile(record, []byte("# ADR-001: Gate\n\n### T1 do the work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("tasks", 0700); err != nil {
		t.Fatal(err)
	}
	for _, fallback := range []bool{false, true} {
		if fallback {
			dir := filepath.Join("ADR-001-control", "tasks")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "T1.md"), []byte("# T1: Test\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		env := &ciUnlistableTasks{}
		cmd := newShared(env).lint(lintIn{Args: []string{record}})
		if cmd.Code != 1 || cmd.Survive == nil || cmd.Survive.TaskReadError == "" || env.listings != 1 {
			t.Errorf("fallback=%t: legacy %d, listing error retained=%t, listings=%d", fallback, cmd.Code, cmd.Survive != nil && cmd.Survive.TaskReadError != "", env.listings)
		}
	}
}
