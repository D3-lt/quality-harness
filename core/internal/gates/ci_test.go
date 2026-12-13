package gates

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/D3-lt/quality-harness/core/hooks"
)

func checkCI(t *testing.T, want int, name string, args ...string) {
	t.Helper()
	if got := CI(name, args); got != want {
		t.Errorf("ci %s %q exited %d, want %d", name, args, got, want)
	}
}

func TestCIRecordGates(t *testing.T) {
	dir := fixture(t)
	t.Setenv("PATH", t.TempDir())
	missing := filepath.Join(dir, "missing.md")
	for _, tc := range []struct{ name, path string }{
		{"adr-judge", "ADR-001-selftest.md"},
		{"adr-debt", "."},
		{"adr-retire-check", "adr-archive/README.md"},
		{"postmortem-verify", "postmortem-selftest.md"},
		{"arch-lint", "architecture.md"},
		{"spec-verify", "spec-selftest.md"},
	} {
		path := filepath.Join(dir, tc.path)
		checkCI(t, 0, tc.name, path)
		checkCI(t, 2, tc.name)
		checkCI(t, 2, tc.name, "")
		checkCI(t, 2, tc.name, "--mistyped", path)
		checkCI(t, 2, tc.name, "-x", path)
		checkCI(t, 4, tc.name, missing)
	}

	doc := filepath.Join(dir, "bad.md")
	put(t, doc, "## Context\nThis is better.\n\n## Decision\nMaybe. TODO\n")
	checkCI(t, 0, "adr-judge", doc)
	checkCI(t, 2, "adr-judge", doc, missing)
	checkCI(t, 1, "postmortem-verify", doc)
	checkCI(t, 4, "postmortem-verify", doc, missing)
	put(t, doc, "## Module Map\n\n## Dependency Contracts\nno checks\n")
	checkCI(t, 1, "arch-lint", doc)
	checkCI(t, 4, "arch-lint", dir)
	empty := t.TempDir()
	invoke(t, 0, "adr-debt", empty)
	checkCI(t, 3, "adr-debt", empty)
	put(t, doc, "## Out of Scope\n\n- Try again (deferred: ADR-999)\n")
	checkCI(t, 1, "adr-debt", empty, dir)

	active, archive := filepath.Join(dir, "adr"), filepath.Join(dir, "adr-archive")
	checkCI(t, 2, "adr-retire-check", "--adopt")
	checkCI(t, 4, "adr-retire-check", "--adopt", active, missing)
	checkCI(t, 0, "adr-retire-check", "--adopt", active, archive)
	readme := filepath.Join(archive, "README.md")
	put(t, filepath.Join(archive, "ADR-001-attachment.txt"), "changed\n")
	checkCI(t, 1, "adr-retire-check", readme)
	put(t, filepath.Join(active, "ADR-003-binary.md"), "\x00")
	checkCI(t, 4, "adr-retire-check", readme)
}

func TestCISpecEvidence(t *testing.T) {
	dir := fixture(t)
	const name = "spec-verify"
	const bound = "test_selftest_fixture.py::test_gates_run"
	path := specFixture(t, dir, bound, "spec", "")
	checkCI(t, 2, name, "--implemented", "--spec", path)
	checkCI(t, 2, name, "--repo=", path)
	checkCI(t, 4, name, "--repo", filepath.Join(dir, "gone"), path)
	invoke(t, 0, name, "--implemented", "--repo", dir, path)
	checkCI(t, 3, name, "--implemented", "--repo", dir, path)
	pending := filepath.Join(dir, "pending.md")
	put(t, pending, contents(t, path))

	specFixture(t, dir, "gone.py::test_missing", "spec", "")
	invoke(t, 2, name, "--repo", dir, path)
	checkCI(t, 1, name, "--repo", dir, path)
	checkCI(t, 1, name, "--implemented", "--repo", dir, pending, path)
	checkCI(t, 1, name, "--implemented", "--repo", dir, path, pending)
	specFixture(t, dir, "unreadable.js::test_missing", "spec", "")
	put(t, filepath.Join(dir, "unreadable.js"), "\xff")
	checkCI(t, 4, name, "--repo", dir, path)

	if runtime.GOOS != "windows" || hooks.BashExecutable() != "" {
		specFixture(t, dir, bound, "implemented", "`echo test_gates_run >> runs; echo test_gates_run failed; exit 1`")
		checkCI(t, 1, name, "--implemented", "--repo", dir, path)
		if ran := strings.Fields(contents(t, filepath.Join(dir, "runs"))); len(ran) != 1 || ran[0] != "test_gates_run" {
			t.Fatalf("expected exactly one execution, got %q", ran)
		}
		specFixture(t, dir, bound, "implemented", "`test -f spec.md && echo test_gates_run`")
		checkCI(t, 0, name, "--implemented", "--repo", dir, path)
	}
	t.Setenv("PATH", t.TempDir())
	specFixture(t, dir, "a_test.go::TestBound", "spec", "")
	checkCI(t, 4, name, "--collect", "--repo", dir, path)
}
