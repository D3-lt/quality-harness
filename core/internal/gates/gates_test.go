package gates

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "..", "tests", "fixtures", "ok"))); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"version":"5.4.3"}`)
	put(t, filepath.Join(dir, "go.mod"), "module fixture.test\n")
	t.Setenv("ADR_LINT_PLUGIN_ROOT", dir)
	return dir
}

func invoke(t *testing.T, want int, name string, args ...string) (string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	if code := run(name, args, &out, &stderr); code != want {
		t.Fatalf("%s %q exited %d, want %d\n%s%s", name, args, code, want, out.String(), stderr.String())
	}
	return out.String(), stderr.String()
}

func has(t *testing.T, got string, snippets ...string) {
	t.Helper()
	for _, s := range snippets {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in\n%s", s, got)
		}
	}
}

func TestInstalledGates(t *testing.T) {
	dir := fixture(t)
	t.Setenv("PATH", t.TempDir()) // Even definition lookup in a Python project must run natively.
	for _, tc := range []struct{ name, path, verdict string }{
		{"adr-judge", "ADR-001-selftest.md", "[JUDGE]"},
		{"adr-debt", ".", "[DEBT]"},
		{"adr-retire-check", "adr-archive/README.md", "[PASS]"},
		{"postmortem-verify", "postmortem-selftest.md", "[PASS]"},
		{"arch-lint", "architecture.md", "[PASS]"},
		{"spec-verify", "spec-selftest.md", "[PASS]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr := invoke(t, 0, tc.name, filepath.Join(dir, tc.path))
			has(t, out, tc.verdict, tc.name+" 5.4.3")
			if stderr != "" {
				t.Errorf("unexpected stderr: %s", stderr)
			}
			out, _ = invoke(t, 0, tc.name, "--help")
			has(t, out, "Usage:", tc.name)
			code := 1
			if tc.name == "adr-judge" || tc.name == "spec-verify" {
				code = 2
			}
			_, stderr = invoke(t, code, tc.name, "--mistyped", "x.md")
			has(t, stderr, "--mistyped")
		})
	}
}

func TestFailuresAndAdvice(t *testing.T) {
	dir := fixture(t)
	doc := filepath.Join(dir, "bad.md")
	put(t, doc, "## Context\nThis is better.\n\n## Decision\nMaybe. TODO\n")
	out, _ := invoke(t, 0, "adr-judge", doc)
	has(t, out, "evidence E1:", "evidence E3: 'better'", "clarity C1:", "clarity C2: 'TODO'", "UNJUDGED E2:", "UNJUDGED C3:")
	out, _ = invoke(t, 0, "adr-judge", "--rubric")
	has(t, out, "E4  A named check can fail FOR THIS ARTIFACT")
	out, _ = invoke(t, 1, "postmortem-verify", doc)
	has(t, out, "[FAIL]", "no YAML frontmatter block")
	put(t, doc, "---\ndate: 2026-01-01\n---\n## Fix\n\n")
	out, _ = invoke(t, 1, "postmortem-verify", doc)
	has(t, out, "section ## Fix is empty", "advice: missing section ## Lesson")
	put(t, doc, "## Module Map\n\n## Dependency Contracts\nno checks\n")
	out, _ = invoke(t, 1, "arch-lint", doc)
	has(t, out, "Module Map has no data rows", "Dependency Contracts: no data rows")
	put(t, doc, "## Out of Scope\n\n- Try again (deferred: ADR-999)\n")
	out, _ = invoke(t, 1, "adr-debt", dir)
	has(t, out, "UNRESOLVED [adr]", "('ADR-999') Try again")
	put(t, filepath.Join(dir, "adr-archive", "ADR-001-attachment.txt"), "changed\n")
	out, _ = invoke(t, 1, "adr-retire-check", filepath.Join(dir, "adr-archive", "README.md"))
	has(t, out, "SHA-256 does not match the frozen decision unit")
	put(t, filepath.Join(dir, "test_selftest_fixture.py"), "# def test_gates_run():\n")
	out, _ = invoke(t, 2, "spec-verify", "--repo", dir, filepath.Join(dir, "spec-selftest.md"))
	has(t, out, "NOTEST", "test_gates_run")
}
