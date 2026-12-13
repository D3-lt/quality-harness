package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func contextQuery(t *testing.T, want int, args ...string) string {
	t.Helper()
	got, out, diagnostic := checkCapture(t, "", func() int { return RunContextCLI(args) })
	if got != want || (want != 2 && diagnostic != "") {
		t.Fatalf("adr-context %q exit %d (want %d): %s %s", args, got, want, out, diagnostic)
	}
	return out
}

func TestContextAudit(t *testing.T) {
	checkFixture(t, "{}")
	source := "# ADR-130: change\n**Status:** Accepted\n**Enforced-by:** `adr-lint`\n**Invalidates:** ADR-001's first rule; ADR-002’s second; ADR-003 — part. ADR-099 is unchanged.\n"
	checkPut(t, "ADR-130-change.md", source)
	checkPut(t, "ADR-001-a.md", "# ADR-001: A\n**Status:** Accepted\n**Enforced-by:** None — a human decides\n**Current scope:** [ADR-130](ADR-130-change.md) amended this.\n**Invalidates:** none — checked against ADR-078\n")
	checkPut(t, "ADR-002-b.md", "# ADR-002: B\n**Status:** Accepted\n**Enforced-by:** None\n**Cross-references:** ADR-130\n\n## Context\nADR-130 mentioned here.\n```\n**Current scope:** ADR-130\n```\n")
	checkPut(t, "ADR-003-c.md", "# ADR-003: C\n**Status:** Accepted (amended by ADR-130)\n\n## Decision\n**Invalidates:** ADR-077\n")
	checkPut(t, "SPEC-101-example.md", "# SPEC-101\n**Status:** Accepted\n**Invalidates:** ADR-078\n")
	catalog := "| ADR | Title | Status |\n|---|---|---|\n| [ADR-001](ADR-001-a.md) | after ADR-130 | Accepted |\n| [ADR-002](ADR-002-b.md) | amended by ADR-130 | Accepted |\n| [ADR-003](ADR-003-c.md) | after ADR-1300 | Accepted |\n"
	checkPut(t, "README.md", catalog)
	var result struct {
		Look                           string
		Checked                        int
		Missing, Enforcement, Unproven []struct{ File, Kind, Source, Target string }
	}
	output := contextQuery(t, 1, "--json", "--audit")
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatal(err)
	}
	if result.Look != "ok" || result.Checked != 3 || len(result.Missing) != 2 || len(result.Unproven) != 0 {
		t.Fatal(output)
	}
	byKind := map[string]string{}
	for _, finding := range result.Missing {
		if finding.Source != "ADR-130" {
			t.Fatal(output)
		}
		byKind[finding.Kind] = finding.Target + " " + finding.File
	}
	if byKind["notice"] != "ADR-002 ADR-002-b.md" || byKind["catalog"] != "ADR-003 README.md" {
		t.Fatal(output)
	}
	for _, f := range result.Enforcement {
		byKind[f.Kind] = f.File
	}
	if len(result.Enforcement) != 3 || byKind["explained"] != "ADR-001-a.md" || byKind["none"] != "ADR-002-b.md" || byKind["absent"] != "ADR-003-c.md" {
		t.Fatal(output)
	}
	checkPut(t, "ADR-002-b.md", strings.Replace(checkGet(t, "ADR-002-b.md"), "**Cross-references:**", "**Amended-by:**", 1))
	checkPut(t, "README.md", strings.Replace(catalog, "ADR-1300", "ADR-130", 1))
	if got := contextQuery(t, 0, "--audit"); !strings.Contains(got, "ADR-003-c.md") || !strings.Contains(got, "a human decides") {
		t.Fatal(got)
	}
}

func TestContextAuditUncertain(t *testing.T) {
	checkFixture(t, "{}")
	putSource := func(value string) {
		checkPut(t, "ADR-012-change.md", "# ADR-012\n**Status:** Accepted\n**Enforced-by:** <check>\n**Invalidates:** "+value+"\n")
	}
	putSource("ADR-002, ADR-003 and ADR-004")
	checkPut(t, "ADR-002-gone.md", workRecord("ADR-002", "Withdrawn"))
	checkPut(t, "ADR-003-old.md", workRecord("ADR-003", "Superseded by ADR-012"))
	out := contextQuery(t, 1, "--audit", "--json")
	if !strings.Contains(out, `"target": "ADR-004"`) || strings.Contains(out, "gone.md") || strings.Contains(out, "old.md") || !strings.Contains(out, `"kind": "empty"`) {
		t.Fatal(out)
	}
	checkPut(t, "ADR-004-lost.md", "\x00")
	checkPut(t, "ADR-005-bad.md", workRecord("ADR-005", "undecided"))
	checkPut(t, "ADR-006-a.md", workRecord("ADR-006", "Accepted"))
	checkPut(t, "ADR-006-b.md", workRecord("ADR-006", "Accepted"))
	putSource("\n- **ADR-004, ADR-005:** retire\n- **ADR-006 and ADR-002:** revise\n\nMore about ADR-088")
	out = contextQuery(t, 3, "--audit", "--json")
	for _, want := range []string{`"look": "PARTIAL"`, `"missing": []`, `"target": "ADR-004"`, `"target": "ADR-005"`, `"target": "ADR-006"`} {
		if !strings.Contains(out, want) || strings.Contains(out, "ADR-088") {
			t.Fatal(out)
		}
	}
	for _, file := range []string{"ADR-004-lost.md", "ADR-005-bad.md", "ADR-006-a.md", "ADR-006-b.md"} {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	putSource("ADR-99999")
	if out := contextQuery(t, 3, "--audit"); !strings.Contains(out, "Invalidates") {
		t.Fatal(out)
	}
}

func TestContextIndex(t *testing.T) {
	checkFixture(t, "{}")
	for _, dir := range []string{"src/sub", "archive", "ADR-001-one/tasks"} {
		if err := os.MkdirAll(filepath.FromSlash(dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	checkPut(t, "ADR-001-one.md", "# ADR-001: one\n**Status:** Accepted\n**Governs:** `src/`, `src/sub/a.go`, `missing.txt`\n")
	checkPut(t, "ADR-001-one/tasks/T1.md", "# Task ADR-001-T1: one\n\n## Affected Files\n\n| File | Change |\n|---|---|\n| `extra.txt` | Edit |\n")
	checkPut(t, "ADR-002-two.md", "# ADR-002: two\n**Status:** Withdrawn\n**Governs:** `SRC/**/*.GO`\n")
	checkPut(t, "archive/ADR-003-old.md", "# ADR-003: old\n**Status:** Accepted\n**Governs:** `src\\sub\\a.go`\n**Invalidates:** ADR-089\n")
	checkPut(t, "archive/README.md", archiveLifecycleLine+"\n| [ADR-003](ADR-003-old.md) | old | governing |\n")
	checkPut(t, "ADR-004-plan.md", "# ADR-004\n**Status:** Proposed\n**Governs:** extra.txt\n")
	for _, file := range []string{"extra.txt", "src/sub/a.go", "src/sub/z.txt", "src-sibling"} {
		checkPut(t, file, "")
	}
	checkGit(t, "add", "--", "src/sub/a.go")
	var result struct {
		Look  string
		Paths []struct {
			Path                           string
			Governing, Graveyard, Unproven []string
		}
	}
	out := contextQuery(t, 0, "--index", "--json")
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	paths := result.Paths
	if result.Look != "ok" || len(paths) != 3 || paths[0].Path != "extra.txt" ||
		!slices.Equal(paths[0].Governing, []string{"ADR-001-one.md"}) || paths[1].Path != "src/sub/a.go" ||
		!slices.Equal(paths[1].Governing, []string{"ADR-001-one.md", "archive/ADR-003-old.md"}) ||
		!slices.Equal(paths[1].Graveyard, []string{"ADR-002-two.md"}) ||
		paths[2].Path != "src/sub/z.txt" || !strings.Contains(out, "missing.txt") {
		t.Fatal(out)
	}
	if out := contextQuery(t, 0, "--audit"); strings.Contains(out, "old.md") || strings.Contains(out, "plan.md") {
		t.Fatal(out)
	}
	checkPut(t, "archive/README.md", archiveLifecycleLine+"\n")
	if out := contextQuery(t, 3, "--index"); !strings.Contains(out, "UNPROVEN") || !strings.Contains(out, "archive/ADR-003-old.md") {
		t.Fatal(out)
	}
	for _, bad := range [][]string{{"--audit", "--index"}, {"--index", "one"}, {"--audit", "--unknown"}} {
		contextQuery(t, 2, bad...)
	}
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "missing"))
	for _, mode := range []string{"--index", "--audit"} {
		if out := contextQuery(t, 3, "--json", mode); !strings.Contains(out, `"look": "UNPROVEN"`) || !strings.Contains(out, `"read": null`) {
			t.Fatal(out)
		}
	}
}

func TestContextAuditDeclarationBoundaries(t *testing.T) {
	checkFixture(t, "{}")
	checkPut(t, "ADR-005-old.md", "# ADR-005\n**Status:** Accepted\n**Enforced-by:** `None`\n**Current scope:** ADR-010 updated the API.\n")
	checkPut(t, "ADR-010-new.md", "# ADR-010\n**Status:** Accepted\n**Invalidates:** [ADR-5](ADR-005-old.md), SPEC-123 — one rule. ADR-900 stays.\n")
	checkPut(t, "README.md", "| ADR | Title |\n|---|---|\n| [ADR-005](ADR-005-old.md) | old | ADR-010 |\n")
	// A cell outside the declared width isn't a visible catalog notice.
	out := contextQuery(t, 1, "--audit", "--json")
	if !strings.Contains(out, `"kind": "catalog"`) || !strings.Contains(out, `"kind": "none"`) || strings.Contains(out, "SPEC-123") || strings.Contains(out, "ADR-900") {
		t.Fatal(out)
	}
	checkPut(t, "ADR-010-new.md", "# ADR-010\n**Status:** Accepted\n**Invalidates:** ADR-999\n**Invalidates:** none\n")
	if out := contextQuery(t, 3, "--audit", "--json"); !strings.Contains(out, `"missing": []`) {
		t.Fatal(out)
	}
}

func TestContextAuditIndentedCode(t *testing.T) {
	for _, indent := range []string{"    ", "\t", "  \t"} {
		before := "# ADR-010\n**Status:** Accepted\n\n"
		for _, marker := range []string{"## Example", "```bash", "~~~", "<!--"} {
			h := readAuditHeader(before+indent+marker+"\n\n**Invalidates:** ADR-001\n", "Accepted")
			if h.malformed || !slices.Equal(h.targets, []string{"ADR-001"}) {
				t.Errorf("%q hid the real declaration: %+v", indent+marker, h)
			}
		}
		h := readAuditHeader(before+indent+"**Current scope:** ADR-002\n"+indent+"**Invalidates:** ADR-003\n"+indent+"**Enforced-by:** check\n", "Accepted")
		// The title is the only visible reference.
		if h.malformed || !slices.Equal(h.notices, []string{"ADR-010"}) || len(h.targets) != 0 || h.enforcement.Kind != "absent" {
			t.Errorf("%q example became a header field: %+v", indent, h)
		}
	}
	for _, example := range []string{
		"   ~~~\n    ~~~\n**Invalidates:** ADR-999\n   ~~~",
		"   <!--\n**Invalidates:** ADR-999\n    -->",
		"Use `<!--` to open a comment.",
	} {
		h := readAuditHeader(example+"\n\n**Invalidates:** ADR-001\n", "")
		if h.malformed || !slices.Equal(h.targets, []string{"ADR-001"}) {
			t.Errorf("%q confused the declaration boundary: %+v", example, h)
		}
	}
	h := readAuditHeader("   **Current scope:** ADR-010\n**Invalidates:**\n  - ADR-001\n    details including <!--\n\n  - ADR-002\n\n   ## Context\n**Invalidates:** ADR-003\n", "")
	if h.malformed || !slices.Equal(h.targets, []string{"ADR-001", "ADR-002"}) || !slices.Equal(h.notices, []string{"ADR-010"}) {
		t.Fatalf("real declarations, loose list or section boundary lost: %+v", h)
	}
}

func TestContextIndexScale(t *testing.T) {
	root := t.TempDir()
	c := &dcCorpus{tracked: &dcPathSet{}}
	for n := range 500 {
		base := fmt.Sprintf("src/%03d", n)
		c.records = append(c.records, &dcRecord{
			file:     filepath.Join(root, fmt.Sprintf("ADR-%03d.md", n)),
			standing: dcStanding{kind: "governing"},
			governs:  []string{base, base + "/a.go", "src/shared/*.go"},
		})
		for _, file := range []string{"a.go", "z.go", "nested/b.go", "other", "README"} {
			c.tracked.files = append(c.tracked.files, base+"/"+file)
		}
	}
	c.tracked.files = append(c.tracked.files, "src/shared/all.GO")
	report := indexRecords(root, c, contextSnapshot{Look: "ok"})
	if len(report.Paths) != 2501 {
		t.Fatalf("indexed %d paths", len(report.Paths))
	}
	for _, i := range []int{0, 99, 1000, 2499, 2500} {
		row := report.Paths[i]
		live, _, _ := c.governing(row.Path, root)
		var want []string
		for _, record := range live {
			want = append(want, filepath.Base(record.file))
		}
		if !slices.Equal(row.Governing, want) {
			t.Fatalf("%s has %d matches, ordinary query has %d", row.Path, len(row.Governing), len(want))
		}
	}
}

func TestContextAuditIgnoresComments(t *testing.T) {
	checkFixture(t, "{}")
	checkPut(t, "ADR-010-new.md", "# ADR-010\n**Status:** Accepted\n**Invalidates:** ADR-001\n")
	checkPut(t, "ADR-001-old.md", "# ADR-001 <!-- ADR-010 -->\n**Status:** Accepted <!-- ADR-010 -->\n**Current scope:** unchanged <!-- ADR-010 -->\n<!--\n**Amended-by:** ADR-010\n**Invalidates:** ADR-999\n-->\n")
	checkPut(t, "README.md", "| ADR | Title |\n|---|---|\n| ADR-001 | old <!-- ADR-010 --> |\n")
	out := contextQuery(t, 1, "--audit", "--json")
	if strings.Contains(out, "ADR-999") || !strings.Contains(out, `"kind": "notice"`) || !strings.Contains(out, `"kind": "catalog"`) {
		t.Fatal(out)
	}
}

func TestContextAuditLooseList(t *testing.T) {
	checkFixture(t, "{}")
	checkPut(t, "ADR-010-new.md", "# ADR-010\n**Status:** Accepted\n**Invalidates:**\n- ADR-001\n\n- ADR-999 — one rule\n  with details here.\n- ADR-998\n")
	checkPut(t, "ADR-001-old.md", "# ADR-001\n**Status:** Accepted\n**Amended-by:** ADR-010\n")
	out := contextQuery(t, 1, "--audit", "--json")
	if !strings.Contains(out, `"target": "ADR-999"`) || !strings.Contains(out, `"target": "ADR-998"`) {
		t.Fatal(out)
	}
}

func TestContextAuditNeedsCatalogTable(t *testing.T) {
	checkFixture(t, "{}")
	checkPut(t, "ADR-010-new.md", "# ADR-010\n**Status:** Accepted\n**Invalidates:** ADR-001\n")
	checkPut(t, "ADR-001-old.md", "# ADR-001\n**Status:** Accepted\n**Current scope:** ADR-010 changed this\n")
	contextQuery(t, 0, "--audit")
	const header = "| ADR | Title |\n|---|---|\n"
	for _, text := range []string{
		"ADR-007 | patch notes\n",
		"| ADR | Title |\n",
		"| Owner | Title |\n|---|---|\n",
		"~~~\n" + header + "~~~\n",
		"    | ADR | Title |\n    |---|---|\n",
	} {
		checkPut(t, "README.md", text)
		contextQuery(t, 0, "--audit")
	}
	checkPut(t, "README.md", header)
	if out := contextQuery(t, 1, "--audit", "--json"); !strings.Contains(out, `"kind": "catalog"`) || !strings.Contains(out, `"target": "ADR-001"`) {
		t.Fatal(out)
	}
	checkPut(t, "README.md", header+"| ADR-001 | after ADR-010 |\n")
	contextQuery(t, 0, "--audit")
}

func TestContextIndexUnreadableTask(t *testing.T) {
	checkFixture(t, "{}")
	checkPut(t, "ADR-001-old.md", "# ADR-001\n**Status:** Accepted\n**Governs:** marker\n")
	dir := filepath.Join("ADR-001-old", "tasks")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	checkPut(t, filepath.Join(dir, "T1.md"), "\x00")
	out := contextQuery(t, 3, "--index", "--json")
	for _, want := range []string{`"look": "PARTIAL"`, `"file": "ADR-001-old/tasks/T1.md"`, `"path": "marker"`} {
		if !strings.Contains(out, want) {
			t.Fatal(out)
		}
	}
	contextQuery(t, 0, "--audit")
}

func TestContextReportsFromSubdirectory(t *testing.T) {
	checkFixture(t, "{}")
	checkPut(t, "ADR-010-new.md", "# ADR-010\n**Status:** Accepted\n**Invalidates:** ADR-999\n**Governs:** marker\n")
	if err := os.Mkdir("src", 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir("src")
	if out := contextQuery(t, 0, "--index", "--json"); !strings.Contains(out, `"path": "marker"`) {
		t.Fatal(out)
	}
	if out := contextQuery(t, 1, "--audit", "--json"); !strings.Contains(out, `"target": "ADR-999"`) {
		t.Fatal(out)
	}
}
