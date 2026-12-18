package step

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/next"
	"github.com/D3-lt/quality-harness/core/hooks"
)

func TestPreviewUsesReadinessAndShowsOnlyOneStep(t *testing.T) {
	root := t.TempDir()
	tasks := filepath.Join(root, "ADR-001-keep", "tasks")
	if err := os.MkdirAll(tasks, 0755); err != nil {
		t.Fatal(err)
	}
	put := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(root, "ADR-001-keep.md"), "# ADR-001: Filter\n\n**Status:** Accepted\n")
	text := "# T1: Test\n\n**Proof map:** v1\n\n## Goal\nKeep order.\n\n## Ordered Steps\n1. [S9] Confirm failing tests.\n2. [S2] Later private instruction.\n\n## Acceptance\n```bash\nnever_exec_this\n```\n\n## Tests\n| Test name | File | Verifies | Covers | Steps |\n| --- | --- | --- | --- | --- |\n| `TestA` | `x_test.go` | order | — | S9, S2 |\n\n## Invariants\nKeep duplicates.\n\n## Stop Condition\nMissing list.\n"
	task := filepath.Join(tasks, "T1.md")
	put(task, text)
	put(filepath.Join(tasks, "T2.md"), "# T2: Blocked\n\n**Depends-on:** T1\n\n## Acceptance\n```bash\ntrue\n```\n")
	put(filepath.Join(tasks, "T3.md"), "# T3: Review\n\n## Acceptance\nAcceptance is human-observed: inspect\n")
	never := func(hooks.Process) hooks.ProcessResult { t.Fatal("unreviewed execution"); return hooks.ProcessResult{} }
	for _, tc := range []struct {
		id     string
		args   []string
		code   int
		action string
	}{
		{"T1", nil, 0, "record_red"}, {"T1", []string{"--check", "S2"}, 3, "record_red"}, {"T2", []string{"--check", "S2"}, 3, "blocked"}, {"T3", nil, 3, "needs_person"},
	} {
		var stdout, stderr bytes.Buffer
		code := run(append([]string{root, "--task", "ADR-001/" + tc.id}, tc.args...), &stdout, &stderr, never)
		var result struct {
			Action, Goal, Invariants, Stop string
			Step                           struct{ ID string }
		}
		if code != tc.code || json.Unmarshal(stdout.Bytes(), &result) != nil || result.Action != tc.action || strings.Contains(stdout.String(), "Later private") || strings.Contains(stdout.String(), "never_exec") {
			t.Errorf("%+v exit=%d out=%q err=%q", tc, code, &stdout, &stderr)
		}
		if tc.id == "T2" && !strings.Contains(stdout.String(), "Waiting for T1") {
			t.Errorf("missing dependency: %q", &stdout)
		}
		if tc.id == "T1" && (result.Step.ID != "S9" || result.Goal != "Keep order." || result.Invariants != "Keep duplicates." || result.Stop != "Missing list.") {
			t.Errorf("lost intent: %+v", result)
		}
	}
	if current, err := os.ReadFile(task); err != nil || string(current) != text {
		t.Fatal("step command changed task evidence")
	}
}

func TestPreviewNamesMissingOwner(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "ADR-001-record", "tasks")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "T1.md"), []byte("# T1: Test\n\n## Acceptance\n\n~~~bash\ntrue\n~~~\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{root, "--task", "ADR-001/T1"}, &out, &errOut, nil); code != 3 || !strings.Contains(out.String(), "no owning record found") {
		t.Errorf("exit %d, out %q, err %q", code, &out, &errOut)
	}
}

func TestTaskAndCorpusMustShareCheckout(t *testing.T) {
	dir := t.TempDir()
	create := func(name string) string {
		root := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Join(root, ".git"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "T1.md"), []byte("task"), 0600); err != nil {
			t.Fatal(err)
		}
		return root
	}
	a, b := create("a"), create("b")
	selected := next.InspectOut{Root: checkout(a), Path: filepath.Join(a, "T1.md")}
	if !sameCheckout(a, selected) {
		t.Fatal("ordinary path refused")
	}
	if sameCheckout(b, selected) {
		t.Fatal("wrong checkout accepted")
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(a, alias); err != nil {
		t.Skip(err)
	}
	selected.Path = filepath.Join(alias, "T1.md")
	if !sameCheckout(alias, selected) {
		t.Fatal("alias for checkout refused")
	}
	t.Run("link before parent", func(t *testing.T) {
		link := filepath.Join(a, "link")
		if err := os.Symlink(filepath.Join(b, ".git"), link); err != nil {
			t.Fatal(err)
		}
		// Do not clean the path: the OS follows the link before reading '..'.
		path := link + string(filepath.Separator) + ".."
		target := path + string(filepath.Separator) + "T1.md"
		actual, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		foreign, err := os.Stat(filepath.Join(b, "T1.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(actual, foreign) {
			t.Skip("this platform collapses the parent before resolving the link")
		}
		if sameCheckout(path, next.InspectOut{Root: checkout(a), Path: target}) {
			t.Error("read a foreign task with this checkout's tests")
		}
	})
	for _, dest := range []string{a, b} {
		linked := filepath.Join(a, "ADR-"+filepath.Base(dest))
		if err := os.Symlink(dest, linked); err != nil {
			t.Fatal(err)
		}
		selected.Path = filepath.Join(linked, "T1.md")
		selected.Root = checkout(linked)
		if sameCheckout(a, selected) {
			t.Errorf("linked task directory accepted: %s", linked)
		}
	}
}
