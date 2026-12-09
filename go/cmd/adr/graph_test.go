package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func putFile(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// graphCorpus is one record with one done task naming testName in tests/x.test.mjs, its fence `echo ok` logged.
func graphCorpus(t *testing.T, testName string) string {
	dir := repo(t)
	h := sha256.Sum256([]byte("echo ok"))
	putFile(t, dir, "tests/y.test.mjs", "import test from 'node:test';\ntest('retired', { skip: 'policy retired' }, () => {});\n")
	putFile(t, dir, "docs/adr/ADR-001-one.md", "# ADR-001: one\n\n**Status:** Accepted\n**Governs:** None\n\n## Context\n\nx\n")
	putFile(t, dir, "docs/adr/ADR-001-one/tasks/README.md", "# tasks\n\n| ID | Title | Status |\n|----|-------|--------|\n| [T1](T1-a.md) | a | done |\n")
	putFile(t, dir, "docs/adr/ADR-001-one/tasks/T1-a.md", "# Task ADR-001-T1: a\n\n**Depends-on:** none\n\n## Acceptance\n\n```bash\necho ok\n```\n\n"+
		"## Tests\n\n| Test name | File | Verifies |\n|-----------|------|----------|\n| `"+testName+"` | `tests/"+map[bool]string{true: "y", false: "x"}[testName == "retired"]+".test.mjs` | it |\n\n"+
		"## Verification Log\n- 2026-12-08 · abc1234 · exit 0 · `echo ok` · acceptance-sha256:"+hex.EncodeToString(h[:])+" · ms:3\n")
	return dir
}

func TestGraphConflictsThroughTheCommand(t *testing.T) {
	graphCorpus(t, "retired")
	r := adr("", "graph", "conflicts")
	must(t, r, 1, "a done task naming a skipped test")
	if !strings.Contains(r.out, "tests\tdocs/adr/ADR-001-one/tasks/T1-a.md:15\tADR-001/T1\t-\ta done task names a skipped test (skip: 'policy retired')") ||
		!strings.Contains(r.out, "# tests: 1 contradiction(s), 0 unproven") {
		t.Fatalf("the finding line and its count:\n%s", r.out)
	}
}

func TestGraphConflictsCleanCorpusExitsZero(t *testing.T) {
	graphCorpus(t, "the record is written")
	r := adr("", "graph", "conflicts")
	must(t, r, 0, "a clean corpus")
	if strings.Count(r.out, "0 contradiction(s), 0 unproven") != 5 {
		t.Fatalf("every query ran and found nothing:\n%s", r.out)
	}
	must(t, adr("", "graph", "conflicts", "--query", "nope"), 2, "an unknown query")
	r = adr("", "graph", "candidates")
	must(t, r, 0, "candidates")
	if strings.TrimSpace(r.out) != "null" && strings.TrimSpace(r.out) != "[]" {
		t.Fatalf("one task shares nothing: %s", r.out)
	}
}
