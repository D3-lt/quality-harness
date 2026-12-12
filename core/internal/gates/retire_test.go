package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func contents(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAdoptChecksObligationsAndDiscovery(t *testing.T) {
	dir := fixture(t)
	active, archive := filepath.Join(dir, "adr"), filepath.Join(dir, "adr-archive")
	out, _ := invoke(t, 0, "adr-retire-check", "--adopt", active, archive)
	has(t, out, "[PASS]", "1 active · 1 archived · 1 accepted archived · 2 obligation(s)")
	put(t, filepath.Join(active, "BACKLOG.md"), "## Follow-ups\n- [x] ADR-001\n- [x] ADR-0011\n")
	put(t, filepath.Join(active, "README.md"), "[broken](missing.md)\n")
	out, _ = invoke(t, 1, "adr-retire-check", "--adopt", active, archive)
	has(t, out, "[MIGRATION-REQUIRED]", "2 archived obligation(s), 1 active BACKLOG receipt(s)", "accepted archived ADR-001 has no exact active-catalog link", "active catalog has a broken link: missing.md")
	out, _ = invoke(t, 1, "adr-retire-check", filepath.Join(archive, "README.md"))
	has(t, out, "archive has 2 obligation(s), active receipt has 1", "active catalog does not link the exact governing record ADR-001")
}

func TestRetireRejectsUntrustedActiveRootBeforeWalking(t *testing.T) {
	dir := fixture(t)
	archive := filepath.Join(dir, "adr-archive")
	readme := filepath.Join(archive, "README.md")
	put(t, readme, "**Active corpus:** ..\n")
	put(t, filepath.Join(dir, "ADR-008-binary.md"), "\x00")
	out, _ := invoke(t, 1, "adr-retire-check", readme)
	has(t, out, "active corpus rejected before traversal", "must be disjoint")
	put(t, readme, "**Active corpus:** ../adr\n")
	put(t, filepath.Join(dir, "adr", "ADR-003-binary.md"), "\x00")
	out, stderr := invoke(t, 2, "adr-retire-check", readme)
	if out != "" {
		t.Errorf("verdict over a partial tree: %s", out)
	}
	has(t, stderr, "could not run:", "ADR-003-binary.md", "NUL byte")
}

func TestRetireCanonicalBytesAndFirstReplacement(t *testing.T) {
	dir := fixture(t)
	archive := filepath.Join(dir, "adr-archive")
	readme := filepath.Join(archive, "README.md")
	for _, file := range []string{"ADR-001-history.md", "ADR-001-attachment.txt"} {
		path := filepath.Join(archive, file)
		put(t, path, strings.ReplaceAll(universalLines(contents(t, path)), "\n", "\r\n"))
	}
	invoke(t, 0, "adr-retire-check", readme)
	old := contents(t, readme)
	put(t, readme, strings.Replace(old, "| governing |", "| superseded by ADR-999 (see ADR-002) |", 1))
	out, _ := invoke(t, 1, "adr-retire-check", readme)
	has(t, out, "replacement ADR-999 does not exist exactly once")
	put(t, readme, strings.Replace(old, "| governing |", "| superseded by (2026-09-10) ADR-002 |", 1))
	invoke(t, 0, "adr-retire-check", readme)
}

func TestRetireAttributesToOwnTitleBeforeYAMLComment(t *testing.T) {
	dir := fixture(t)
	archive := filepath.Join(dir, "adr-archive")
	put(t, filepath.Join(archive, "ADR-040-existing.md"), "---\n# ADR-999: comment\nstatus: withdrawn\n---\n# ADR-040: real\n\n## Decision\n\nx\n\n## Follow-ups\n\n- [ ] one obligation\n")
	out, _ := invoke(t, 1, "adr-retire-check", filepath.Join(archive, "README.md"))
	has(t, out, "ADR-040: 1 archived obligation(s) belong to no record")
	if strings.Contains(out, "ADR-999") {
		t.Fatal(out)
	}
}

func TestGateCouldNotRunIsNotAContentFinding(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "does-not-exist.md")
	for _, tc := range []struct {
		name string
		code int
		why  string
	}{
		{"adr-judge", 2, "record not found:"},
		{"postmortem-verify", 2, "could not run:"},
		{"arch-lint", 1, "file not found:"},
		{"adr-debt", 1, "not a directory:"},
		{"adr-retire-check", 1, "archive README not found:"},
		{"spec-verify", 4, "could not run:"},
	} {
		out, stderr := invoke(t, tc.code, tc.name, path)
		has(t, out+stderr, tc.why)
	}
	out, _ := invoke(t, 1, "adr-retire-check", root)
	has(t, out, "expected the archive's README FILE")
}

func TestJudgeContinuationAndVacuity(t *testing.T) {
	body := "## Context\nMeasured 5 ms\n## Decision\nWe will use it.\n## Alternatives Considered\n" +
		"- Alternative\n  rejected because it was slower\n- Other — has high maintenance overhead\n" +
		"## Consequences\n**Negative:** More work\nADR-XXX\n```\nTODO\n```\n"
	issues, unjudged := judgeProse(body)
	if len(issues)+len(unjudged) > 0 {
		t.Fatalf("%v %v", issues, unjudged)
	}
	issues, unjudged = judgeProse("## Context\n```\nTODO\n```\n")
	if len(issues) > 0 || len(unjudged) != 4 {
		t.Fatalf("%v %v", issues, unjudged)
	}
}
