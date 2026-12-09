package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"adrlint/adrdoc"
	"adrlint/corpus"
	"adrlint/ixfile"
)

// capEnv is the process, with the two output streams kept for the test.
type capEnv struct {
	corpus.Real
	mu       sync.Mutex
	out, err strings.Builder
}

func (c *capEnv) Write(in corpus.WriteIn) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if in.Stream == corpus.Stderr {
		c.err.WriteString(in.Text)
	} else {
		c.out.WriteString(in.Text)
	}
	return nil
}

// repo makes a git repository under a directory whose path holds a space, and moves the test into it.
func repo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "a repo")
	if err := os.MkdirAll(filepath.Join(dir, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tests", "x.test.mjs"), []byte("import test from 'node:test';\ntest('the record is written', () => {});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	t.Chdir(dir)
	return dir
}

type result struct {
	code     int
	out, err string
}

func adr(stdin string, args ...string) result {
	env := &capEnv{}
	code := run(runIn{Env: env, Args: args, Stdin: func() string { return stdin }})
	return result{code, env.out.String(), env.err.String()}
}

func must(t *testing.T, r result, want int, what string) {
	t.Helper()
	if r.code != want {
		t.Fatalf("%s: exit %d, want %d\nstdout: %s\nstderr: %s", what, r.code, want, r.out, r.err)
	}
}

func glob1(t *testing.T, pattern string) string {
	t.Helper()
	m, _ := filepath.Glob(pattern)
	if len(m) != 1 {
		t.Fatalf("%s: %d matches", pattern, len(m))
	}
	return m[0]
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func parseDoc(t *testing.T, text string) adrdoc.Doc {
	t.Helper()
	p, err := adrdoc.Parse(adrdoc.ParseIn{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return p.Doc
}

func canonical(t *testing.T, p string) {
	t.Helper()
	if c := adrdoc.Canonical(adrdoc.CanonicalIn{Text: readFile(t, p)}); !c.Canonical {
		t.Fatalf("%s is not canonical", p)
	}
}

// Every command, applied in a fresh repository, writes canonical files; each refusal leaves the files as they were.
func TestEveryCommandWritesCanonicalFiles(t *testing.T) {
	dir := repo(t)
	must(t, adr("", "new", "A first decision: pipes | and *stars*"), 0, "new")
	rec := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*.md"))
	must(t, adr("", "task", "add", "ADR-1", "Write the | thing"), 0, "task add")
	must(t, adr("", "task", "add", "ADR-001", "Prove the thing"), 0, "task add")
	must(t, adr("", "link", "ADR-1/T2", "depends_on", "ADR-1/T1"), 0, "link")
	must(t, adr("", "tests", "add", "ADR-1/T1", "tests/x.test.mjs", "the record is written", "--steps", "S1"), 0, "tests add")
	must(t, adr("Decided.\n\n```\n## inside a fence\n```\n", "set-section", "ADR-1", "Decision"), 0, "set-section")
	must(t, adr("", "status", "set", "ADR-1/T1", "partial"), 0, "status task")
	must(t, adr("", "status", "set", "ADR-1", "accepted"), 0, "status record")

	readme := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/README.md"))
	t1 := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md"))
	t2 := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T2-*.md"))
	for _, p := range []string{rec, readme, t1, t2} {
		canonical(t, p)
	}
	rows := indexRows(parseDoc(t, readFile(t, readme)))
	if c := cells(rows["T1"]); len(c) != 5 || strings.TrimSpace(c[1]) != `Write the \| thing` || strings.TrimSpace(c[2]) != "partial" {
		t.Fatalf("README row of T1: %q", rows["T1"])
	}
	if !strings.Contains(readFile(t, t2), "**Depends-on:** T1\n") || !strings.Contains(readFile(t, rec), "**Status:** Accepted\n") {
		t.Fatal("link or status not written")
	}
	if !strings.Contains(readFile(t, t1), "| `the record is written` | `tests/x.test.mjs` | — | — | S1 |") {
		t.Fatal("Tests row not written")
	}

	before := map[string]string{}
	for _, p := range []string{rec, readme, t1, t2} {
		before[p] = readFile(t, p)
	}
	for _, c := range []struct {
		what  string
		stdin string
		args  []string
		says  string
	}{
		{"a cycle", "", []string{"link", "ADR-1/T1", "depends_on", "ADR-1/T2"}, "makes a cycle"},
		{"a Verification Log by hand", "- 2026-12-08 · abc · exit 0 · `x`\n", []string{"set-section", "ADR-1/T1", "Verification Log"}, "tool-written"},
		{"a Mutation Log by hand", "- x\n", []string{"set-section", "ADR-1/T1", "Mutation Log"}, "tool-written"},
		{"a section that opens another", "text\n## Smuggled\n", []string{"set-section", "ADR-1", "Decision"}, "another section"},
		{"a fence left open", "```\nopen\n", []string{"set-section", "ADR-1", "Decision"}, "fence open"},
		{"done with no evidence", "", []string{"status", "set", "ADR-1/T1", "done"}, "Verification Log has no exit-0 entry"},
		{"a record moved back", "", []string{"status", "set", "ADR-1", "proposed"}, "not a legal move"},
		{"superseded (deferred)", "", []string{"status", "set", "ADR-1", "superseded"}, "deferred"},
		{"blocked with no Blocked-on", "", []string{"status", "set", "ADR-1/T2", "blocked"}, "Blocked-on"},
		{"a word the lint does not read", "", []string{"status", "set", "ADR-1/T2", "finished"}, "not a task status"},
		{"a test the file does not define", "", []string{"tests", "add", "ADR-1/T1", "tests/x.test.mjs", "no such test"}, "defines no test"},
		{"a title on two lines", "", []string{"task", "add", "ADR-1", "a\nb"}, "one line"},
	} {
		r := adr(c.stdin, c.args...)
		if r.code != 1 || !strings.Contains(r.err, c.says) {
			t.Errorf("%s: exit %d, stderr %q; want exit 1 saying %q", c.what, r.code, r.err, c.says)
		}
	}
	for p, b := range before {
		if readFile(t, p) != b {
			t.Errorf("%s changed under a refused command", p)
		}
	}
}

// Four task adds at once on one record: T1..T4, each once, each with its README row.
func TestConcurrentTaskAddsTakeTheNextNumberEach(t *testing.T) {
	dir := repo(t)
	must(t, adr("", "new", "Parallel"), 0, "new")
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = adr("", "task", "add", "ADR-1", fmt.Sprintf("Task %d", i)).code
		}()
	}
	wg.Wait()
	for i, c := range codes {
		if c != 0 {
			t.Fatalf("task add %d: exit %d", i, c)
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T*.md"))
	var ids []string
	for _, f := range files {
		ids = append(ids, strings.SplitN(filepath.Base(f), "-", 2)[0])
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "T1,T2,T3,T4" {
		t.Fatalf("task files: %v", ids)
	}
	readme := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/README.md"))
	if rows := indexRows(parseDoc(t, readFile(t, readme))); len(rows) != 4 {
		t.Fatalf("README rows: %v", rows)
	}
}

// A file changed by hand is refused, and left as it is, until normalize reads it back.
func TestHandEditIsRefusedUntilNormalized(t *testing.T) {
	dir := repo(t)
	must(t, adr("", "new", "Edited"), 0, "new")
	must(t, adr("", "task", "add", "ADR-1", "One"), 0, "task add")
	t1 := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md"))
	edited := strings.Replace(readFile(t, t1), "Not written yet.\n\n## Affected", "Written by hand.\n\n\n## Affected", 1)
	if err := os.WriteFile(t1, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	r := adr("Goal.\n", "set-section", "ADR-1/T1", "Goal")
	if r.code != 1 || !strings.Contains(r.err, "changed by hand") || !strings.Contains(r.err, "adr normalize") {
		t.Fatalf("hand edit not refused: %d %q", r.code, r.err)
	}
	if readFile(t, t1) != edited {
		t.Fatal("a refused command wrote the file")
	}
	n := adr("", "normalize", t1)
	must(t, n, 0, "normalize")
	if !strings.Contains(n.out, "-\n") && !strings.Contains(n.out, "@@") {
		t.Fatalf("normalize showed no diff: %q", n.out)
	}
	canonical(t, t1)
	if !strings.Contains(readFile(t, t1), "Written by hand.") {
		t.Fatal("normalize lost the hand-written text")
	}
	must(t, adr("Goal.\n", "set-section", "ADR-1/T1", "Goal"), 0, "set-section after normalize")
}

// A file the index never saw is written only when it is canonical; normalize admits the others.
func TestUnindexedFileMustBeCanonical(t *testing.T) {
	dir := repo(t)
	if err := os.MkdirAll(filepath.Join(dir, "docs/adr"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "docs/adr/ADR-005-by-hand.md")
	if err := os.WriteFile(p, []byte("# ADR-005: By hand\n\n**Status:** Proposed\n\n\n## Context\n\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := adr("", "status", "set", "ADR-5", "accepted")
	if r.code != 1 || !strings.Contains(r.err, "not in canonical form") {
		t.Fatalf("non-canonical unindexed file not refused: %d %q", r.code, r.err)
	}
	must(t, adr("", "normalize", "docs/adr/ADR-005-by-hand.md"), 0, "normalize")
	must(t, adr("", "status", "set", "ADR-5", "accepted"), 0, "status after normalize")
	must(t, adr("", "new", "Next"), 0, "new after a hand-made record")
	glob1(t, filepath.Join(dir, "docs/adr/ADR-006-next.md"))
}

// --dry-run prints the diff and writes nothing, the index included.
func TestDryRunWritesNothing(t *testing.T) {
	dir := repo(t)
	r := adr("", "--dry-run", "new", "Dry")
	must(t, r, 0, "dry new")
	if !strings.Contains(r.out, "+# ADR-001: Dry") || !strings.Contains(r.out, "nothing written") {
		t.Fatalf("dry run output: %q", r.out)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "docs/adr/*")); len(m) != 0 {
		t.Fatalf("dry run wrote %v", m)
	}
	idx := filepath.Join(dir, ".git", "quality-harness", "adr.index")
	if _, err := os.Stat(idx); err == nil {
		t.Fatal("dry run wrote the index")
	}
}

// The index file is shared: adr rewrites only this worktree's graph and keeps every other line, in order.
func TestSaveKeepsOtherLines(t *testing.T) {
	dir := repo(t)
	idx := filepath.Join(dir, ".git", "quality-harness", "adr.index")
	if err := os.MkdirAll(filepath.Dir(idx), 0o755); err != nil {
		t.Fatal(err)
	}
	others := "<n:0> <qh:kind> \"read\" .\n<n:0> <qh:key> \"/x\" .\n<n:0> <qh:sha> \"b:1\" .\n<g:a> <qh:reads> <n:0> <g:a> .\n" +
		"<a:ADR-009> <qh:path> \"docs/adr/ADR-009-x.md\" <w:other> .\n"
	if err := os.WriteFile(idx, ixfile.Seal(ixfile.FormatLine()+others), 0o644); err != nil {
		t.Fatal(err)
	}
	must(t, adr("", "new", "Shared"), 0, "new")
	body, err := ixfile.Open([]byte(readFile(t, idx)))
	if err != nil {
		t.Fatalf("index after adr: %v", err)
	}
	if !strings.HasPrefix(body, ixfile.FormatLine()+others) {
		t.Fatalf("the other lines were not kept first and in order:\n%s", body)
	}
	if !strings.Contains(body, "<a:ADR-001> <qh:kind> \"record\"") {
		t.Fatalf("this worktree's graph missing:\n%s", body)
	}
}
