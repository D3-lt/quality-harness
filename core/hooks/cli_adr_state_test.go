package hooks

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestADRStateNamesAndUnreadable(t *testing.T) {
	root, listing := workFixture(t, map[string]string{
		"docs/adr/use-postgres.md":      workRecord("Use Postgres", "Accepted"),
		"docs/adr/ADR-007-numbered.md":  workRecord("ADR-007: numbered", "Accepted"),
		"docs/adr/2026-09-01-dated.md":  workRecord("Dated", "Accepted"),
		"docs/adr/ADR-008-pending.md":   workRecord("ADR-008: pending", "Draft"),
		"docs/adr/ADR-009-fullwidth.md": strings.Replace(workRecord("ADR-009: Fullwidth", "Accepted"), "**Status:**", "**Status：**", 1),
	})
	report := readADRState(root, dcAdrCorpus(root, listing, dcScreenBudget, dcPlatform()))
	if report.Look != "ok" || report.Read != 3 || report.Governing != 3 || len(report.Unread) != 2 || len(report.Orphans) != 3 {
		t.Fatalf("%+v\n%s", report, report.text())
	}
	for _, expected := range []string{"use-postgres", "ADR-007", "2026-09-01-dated", "Proposed or Draft", "ADR-009-fullwidth.md", "no **Status:** line"} {
		if !strings.Contains(report.text(), expected) {
			t.Errorf("missing %s in %s", expected, report.text())
		}
	}
	raw, err := json.Marshal(report)
	if err != nil || !strings.Contains(string(raw), `"status":null,"reason":null`) || !strings.Contains(string(raw), `"notRead":[]`) {
		t.Fatalf("%s (%v)", raw, err)
	}
}

func TestADRStateSupersessionAndAuthority(t *testing.T) {
	root, listing := workFixture(t, map[string]string{
		"docs/adr/ADR-001-old.md":        workRecord("ADR-001: old", "Superseded by ADR-002"),
		"docs/adr/ADR-002-now.md":        workRecord("ADR-002: now", "Accepted") + "**Governs:** `app.go`\n",
		"docs/adr/ADR-003-also.md":       workRecord("ADR-003: also", "Accepted") + "**Governs:** `app.go`\n",
		"docs/adr/ADR-004-plan.md":       workRecord("ADR-004: plan", "Proposed"),
		"docs/adr/ADR-005-other.md":      workRecord("ADR-005: other", "Superseded by ADR-004"),
		"docs/adr/ADR-006-unknown.md":    workRecord("ADR-006: unknown", "Superseded by ADR-999"),
		"other/adr/ADR-003-duplicate.md": workRecord("ADR-003: duplicate", "Draft"),
	})
	s := readADRState(root, dcAdrCorpus(root, listing, dcScreenBudget, dcPlatform()))
	if len(s.Dangling) != 1 || s.Dangling[0].ID != "ADR-006" || len(s.ByUnread) != 1 || s.ByUnread[0].Target != "ADR-004" || len(s.DuplicateIDs) != 1 || len(s.Contested) != 1 || len(s.Areas) != 1 || len(s.Areas[0].Replaced) != 1 || !slices.Equal(s.Unmatched, []string{"app.go"}) {
		t.Fatalf("%+v\n%s", s, s.text())
	}
	for _, expected := range []string{"replaced ADR-001", "ADR-002 and ADR-003", "one record", "its Status could not be read"} {
		if !strings.Contains(s.text(), expected) {
			t.Errorf("missing %s in %s", expected, s.text())
		}
	}
}

func TestADRStatePartialAndQuoting(t *testing.T) {
	root, listing := workFixture(t, map[string]string{"docs/adr/ADR-001-binary.md": "\x00**Status:** Accepted\n"})
	report := readADRState(root, dcAdrCorpus(root, listing, dcScreenBudget, dcPlatform()))
	if report.Look != "PARTIAL" || report.Read != 0 || !strings.Contains(report.text(), "could-not-look") || len(report.Unread) != 1 || report.Unread[0].Reason == nil {
		t.Fatalf("%+v", report)
	}
	if got := quotedCorpusText("\x1b[31mred\x1b[0m\n«test» <script>\u202e"); got != "«red ‹test› ‹script›»" {
		t.Fatal(got)
	}
	if got := terminalText("a\x00\tb\nc\u202ed"); got != "a\\u{0}\tb\nc\\u{202e}d" {
		t.Fatal(got)
	}
}
