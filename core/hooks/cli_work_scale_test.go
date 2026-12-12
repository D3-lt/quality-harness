package hooks

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDecisionCorpusTaskOwnershipOrder(t *testing.T) {
	root, listing := workFixture(t, map[string]string{
		"docs/adr/ADR-007-zeta.md":              workRecord("ADR-007: active", "Accepted"),
		"docs/adr/ADR-007-reserved.md":          workRecord("ADR-036: different identity", "Accepted"),
		"docs/adr/ADR-000.md":                   workRecord("ADR-000: zero", "Accepted"),
		"docs/adr/2026-03-01-example.md":        workRecord("A dated decision", "Accepted"),
		"docs/adr/007-first/tasks/T1.md":        "first",
		"docs/adr/ADR-007-zeta/tasks/T2.md":     "second",
		"docs/adr/adr-7-extra/tasks/T3.md":      "third",
		"docs/adr/ADR-007-reserved/tasks/T4.md": "claimed by its exact stem only",
		"docs/adr/tasks/T5.md":                  "ADR_00007 and adr 7 and ADR-007",
		"docs/adr/tasks/T6.md":                  "XADR7 and ADR-000",
		"docs/adr/tasks/T7.md":                  "ADR-007_suffix and ADR-70 and ADR_0 and XADR-000",
		"docs/adr/tasks/T8.md":                  "[dated](../2026-03-01-example.md) and ADR-7",
		"docs/adr/tasks/README.md":              "ADR-007",
	})
	c := dcQueryCorpus(root, listing)
	want := map[string][]string{
		"ADR-007":            {"007-first/tasks/T1.md", "ADR-007-zeta/tasks/T2.md", "adr-7-extra/tasks/T3.md", "tasks/T5.md", "tasks/T6.md", "tasks/T8.md"},
		"ADR-036":            {"ADR-007-reserved/tasks/T4.md"},
		"ADR-000":            {"tasks/T6.md"},
		"2026-03-01-example": {"tasks/T8.md"},
	}
	if len(c.records) != len(want) || c.look != "ok" {
		t.Fatalf("read %d records with %q: %+v", len(c.records), c.look, c.unreadable)
	}
	for _, record := range c.records {
		var got []string
		for _, file := range record.taskFiles {
			got = append(got, filepath.ToSlash(relPath(filepath.Join(root, "docs", "adr"), file)))
		}
		if !slices.Equal(got, want[record.id]) {
			t.Errorf("%s: got %q, want %q", record.id, got, want[record.id])
		}
	}
}

func TestDecisionCorpusQueryBudget(t *testing.T) {
	const count = 300
	root, listing := manyDecisions(t, count, 0, false)
	hook := dcAdrCorpus(root, listing, dcScreenBudget, dcPlatform())
	if hook.look != "PARTIAL" || len(hook.records) != 200 || len(hook.unreadable) != 1 || !strings.Contains(hook.unreadable[0].reason, "200 records") {
		t.Fatalf("hook: look=%s, read=%d, unread=%v", hook.look, len(hook.records), hook.unreadable)
	}
	query := dcQueryCorpus(root, listing)
	if query.look != "ok" || len(query.records) != count {
		t.Fatalf("query: look=%s, read=%d, unread=%v", query.look, len(query.records), query.unreadable)
	}
}

func manyDecisions(t testing.TB, count, perRecord int, shared bool) (string, []string) {
	t.Helper()
	files := map[string]string{}
	for i := 1; i <= count; i++ {
		record := fmt.Sprintf("ADR-%03d-example", i)
		files["docs/adr/"+record+".md"] = workRecord(record, "Accepted")
		for j := 1; j <= perRecord; j++ {
			task := fmt.Sprintf("docs/adr/%s/tasks/T%d.md", record, j)
			if shared {
				task = fmt.Sprintf("docs/adr/tasks/T%d.md", (i-1)*perRecord+j)
			}
			files[task] = fmt.Sprintf("# Task ADR-%03d-T%d: example\n\n## Affected Files\n\n| File | Change |\n| --- | --- |\n| src/%d.go | Edit |\n", i, j, i)
		}
	}
	return workFixture(t, files)
}

func TestDecisionCorpusHeadingBoundaries(t *testing.T) {
	for _, separator := range []string{"\n", "\r", "\r\n", "\u2028", "\u2029", "\u0085", "\f"} {
		for _, heading := range []struct {
			pattern dcRx
			text    string
		}{
			{dcTitleHeading, "# \nA title"},
			{dcGovernsHeader, "  **GOVERNs:** src/**/*.go"},
			{dcEnforcedHeader, "\tEnforced-by: checks"},
		} {
			input := "🐾x" + heading.text + separator + heading.text + separator + "more"
			want, oldOK := dcExec(heading.pattern, 1, dcUTF16(input), 0)
			got, ok := dcExecHeading(heading.pattern, input)
			if oldOK != ok || want.start != got.start || want.end != got.end || !slices.Equal(got.caps, want.caps) {
				t.Errorf("different match for %q: %#v vs %#v", input, got, want)
			}
		}
	}
}

func TestDecisionCorpusDeclarationSet(t *testing.T) {
	files := []string{"./src/sub/main.go", "src-sibling", "internal\\a.go", "LIB/a.go", "lib/🐾.go", "doc/a\nb.md", "odd/K.out", "dotted/./index.js"}
	copyOf := slices.Clone(files)
	matcher := dcPathSet{files: files}
	for _, declaration := range []string{"", "./", "src", "./src/", "src/sub/main.go", "SRC", "src-", "src-sibling", "src-missing",
		"internal/", "internal\\a.go", "internal\\*.go", "S*/*/*.go", "src/**/main.go", "LIB/*.GO", "lib/??.go", "doc/**.md", "doc/*.md",
		"odd/k.*", "odd/K.*", "dotted/index.js", "dotted/./index.js", "absent/**", "././src/**"} {
		want := slices.ContainsFunc(files, func(path string) bool { return dcPathMatchesDeclaration(path, declaration) })
		if matcher.matches(declaration) != want || matcher.matches(declaration) != want {
			t.Errorf("%q differs from checking each candidate (want %v)", declaration, want)
		}
	}
	if !slices.Equal(files, copyOf) {
		t.Errorf("query reordered the corpus: %q", files)
	}
}

func TestWorkNextSharedPlanCoverage(t *testing.T) {
	const ready = "**Status:** Ready-for-ADR\n\nID | Text | Tag\n---|---|---\n"
	root, listing := workFixture(t, map[string]string{
		"docs/adr/ADR-001-a.md":          workRecord("ADR-001: a", "Proposed"),
		"docs/adr/ADR-002-b.md":          workRecord("ADR-002: b", "Proposed"),
		"docs/adr/tasks/T1.md":           "**Covers:** F-1\n",
		"docs/adr/ADR-001-a/tasks/T2.md": "**Covers:** F-2\n",
		"docs/specs/one.md":              ready + "F-1 | one | @spec\nF-2 | two | @spec\n",
		"docs/specs/two.md":              ready + "F-3 | three | @spec\n",
	})
	c := dcQueryCorpus(root, listing)
	plans := workPlanTasks(c.unreadable)
	if len(c.unreadable) != 2 || !slices.Equal(plans, []string{filepath.Join(root, "docs", "adr", "tasks", "T1.md"), filepath.Join(root, "docs", "adr", "ADR-001-a", "tasks", "T2.md")}) {
		t.Fatalf("plan tasks %v from %v", plans, c.unreadable)
	}
	specs := []string{filepath.Join(root, "docs", "specs", "one.md"), filepath.Join(root, "docs", "specs", "two.md")}
	uncovered, unproven := workSpecCoverage(root, c, specs, plans)
	if !slices.Equal(uncovered, specs[1:]) || len(unproven) != 0 {
		t.Fatalf("uncovered: %v, unproven: %v", uncovered, unproven)
	}
}

func BenchmarkDecisionCorpus(b *testing.B) {
	for _, shared := range []bool{false, true} {
		b.Run(fmt.Sprintf("shared=%t", shared), func(b *testing.B) {
			root, listing := manyDecisions(b, 300, 3, shared)
			b.ReportAllocs()
			for b.Loop() {
				c := dcQueryCorpus(root, listing)
				if c.look != "ok" || len(c.records) != 300 || len(c.records[299].taskFiles) != 3 {
					b.Fatalf("incomplete scan: %s (%d records)", c.look, len(c.records))
				}
			}
		})
	}
}
