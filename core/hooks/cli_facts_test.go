package hooks

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFactsRoute(t *testing.T) {
	record := "## Existing Primitives Audit\n## Decision\n## Alternatives Considered\n## Consequences\n"
	for _, tc := range []struct{ file, source, want string }{
		{"note.md", "~~~\n" + record + "~~~", ""},
		{"note.md", "<!--\n~~~\n-->\n" + record, "record"},
		{"note.md", "<PRE>\n" + record + "</pre>", ""},
		{"note.md", "# ADR-008-T2: fact", "task"},
		{"tasks/README.MD", "# ADR-008\n" + record, "task"},
		{`C:\work\tasks\README.md`, "# ADR-008\n" + record, "task"},
		{`C:\work\tasks\T1.md`, "plain", "task"},
		{`C:\work\ADR-008.md`, "plain", "record"},
		{`C:\work\architecture.md`, "plain", "architecture"},
		{"note.md", "---\ncategory: mistake\n---\n## Symptom\n## Root Cause\n## Investigation\n## Lesson", "postmortem"},
		{"notes/old.md", "# Architecture: app\n## Dependency Contracts", "architecture"},
		{"other.md", "## Facts\n## Grill Log", "spec"},
		{"docs/specs/drop.md", "plain", "spec"},
		{"docs/postmortems/any.md", "plain", "postmortem"},
	} {
		got := factsRoute(tc.file, "\ufeff"+strings.ReplaceAll(tc.source, "\n", "\r\n"))
		if got != tc.want {
			t.Errorf("%s %q: got %s want %s", tc.file, tc.source, got, tc.want)
		}
	}
}

func TestFactsPass(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "ADR-100.md")
	task := filepath.Join(dir, "tasks", "T1.md")
	mustWrite := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Dir(task), 0700); err != nil {
		t.Fatal(err)
	}
	mustWrite(file, "# ADR-100: Purpose\n## Existing Primitives Audit\n## Decision\n## Alternatives Considered\n## Consequences\n")
	mustWrite(task, "# Task ADR-100-T1: examine it\n")
	ledger := filepath.Join(dir, "pass")
	t.Setenv("QUALITY_HARNESS_ADR_LEDGER", ledger)
	t.Setenv("QH_ADR_LINT_DEFER", "")
	var calls []string
	code := 3
	var out, stderr strings.Builder
	check := func(name string, args []string, w io.Writer) int {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if code == 3 {
			fmt.Fprintln(w, "  unproven: owner missing")
		}
		return code
	}
	run := func(boundary string) {
		t.Helper()
		if rc := runFacts([]string{task, boundary, ""}, check, &out, &stderr); rc != 0 {
			t.Fatal(rc)
		}
	}
	run("Stop")
	if out.Len() != 0 || !strings.Contains(stderr.String(), "UNPROVEN: adr-lint could not decide (exit 3): owner missing") {
		t.Fatal(out.String(), stderr.String())
	}
	code = 0
	run("Stop")
	run("Stop")
	run("PostToolUse")
	if len(calls) != 3 || calls[0] != "adr-lint "+file+" "+filepath.Dir(task) {
		t.Fatal(calls)
	}
	mustWrite(task, "# Task ADR-101-T1: stranger\n")
	run("PostToolUse")
	if !strings.Contains(out.String(), "expected exactly one owning ADR (ADR-101-T1), found 0") {
		t.Fatal(out.String())
	}
}

func TestFactsLockPath(t *testing.T) {
	file := "src/sample.go"
	for _, tc := range []struct {
		contents string
		want     bool
	}{
		{"## Affected\n" + file + "\n## Tests\nother.go", false},
		{"## Tests\nSRC\\Sample.go", true},
		{"## Tests\nsrc/nested/../sample.go", true},
		{"## Tests\n~~~\n" + file + "\n~~~", true},
		{"## Tests\n## Verification Log\n" + file, false},
		{"~~~\n## Tests\n" + file + "\n~~~", false},
	} {
		if factsMention(tc.contents, file) != tc.want {
			t.Fatal(tc.contents)
		}
	}
}
