package lint

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
)

func TestBatchIndexRechecksChangedTasksAndRecords(t *testing.T) {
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
	t.Setenv("QH_ADR_LINT_INDEX_FILE", filepath.Join(home, "index"))
	t.Setenv("QH_ADR_LINT_INDEX_PROFILE", "on")
	// Even an invalid worker count must finish.
	t.Setenv("ADR_LINT_WORKERS", "0")
	names := []string{"one/ADR-001-selftest.md", "two/ADR-001-selftest.md"}
	for _, dir := range []string{"one", "two"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS("../../../tests/fixtures/ok")); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	for _, args := range [][]string{{"init", "-q"}, {"add", "--all"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "fixture"}} {
		if out, err := exec.CommandContext(t.Context(), "git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	list := filepath.Join(home, "records")
	write := func(p string, b []byte) {
		t.Helper()
		if err := os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(list, []byte(strings.Join(names, "\n")+"\n"))
	env := corpus.Real{}
	keys := [][]string{{names[0]}, {names[1]}}
	cached := func(want bool) {
		t.Helper()
		ix := openIndexed(env, keys)
		for _, key := range keys {
			_, ok := ix.hit(key)
			if ok != want {
				t.Fatalf("cache hit for %s = %v, want %v", key, ok, want)
			}
		}
	}
	for _, p := range []string{"one/tasks/T1-fixture.md", names[1]} {
		if got := batch(env, list); got != 0 {
			t.Fatalf("valid baseline exited %d", got)
		}
		cached(true)
		original, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		write(p, append([]byte{0}, original[1:]...))
		cached(false)
		got := batch(env, list)
		t.Setenv("QH_ADR_LINT_INDEX", "off")
		if full := batch(env, list); got == 0 || got != full {
			t.Fatalf("after %s changed: batch=%d, full=%d", p, got, full)
		}
		t.Setenv("QH_ADR_LINT_INDEX", "on")
		write(p, original)
	}
	if got := batch(env, list); got != 0 {
		t.Fatalf("restored batch exited %d", got)
	}
}
