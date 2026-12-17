package hooks

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"adrlint/corpus"
	"adrlint/next"
)

func TestWorkNextCarriesThePendingDecisionWithoutOfferingTheTask(t *testing.T) {
	const file = "docs/adr/ADR-001-export/tasks/T1-export.md"
	const header = "**Awaiting-decision:** CSV or JSON?\n"
	for _, tc := range []struct {
		name, status, head string
		waiting            bool
	}{
		{"choice", "Accepted", header, true},
		{"resolved", "Accepted", "", false},
		{"withdrawn", "Accepted", "**Status:** withdrawn\n" + header, false},
		{"plan", "Proposed", header, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, listing := workFixture(t, map[string]string{
				"docs/adr/ADR-001-export.md": workRecord("ADR-001: Export", tc.status),
				file:                         "# Task ADR-001-T1: Export\n\n" + tc.head + "\n## Acceptance\n\n```bash\npreview\n```\n",
			})
			calls := 0
			s := workObserve(root, listing, func(_ string, args []string, input []byte, _ time.Duration, _ int) (int, string, string) {
				calls++
				out := next.Main(next.MainIn{Args: args, Stdin: bytes.NewReader(input), Env: corpus.Real{}})
				return out.Code, out.Stdout, out.Stderr
			})
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			var summary struct {
				Tasks []string `json:"tasksAwaitingDecision"`
			}
			if err := json.Unmarshal(raw, &summary); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || s.Look != "ok" || len(s.ReadinessUnproven) > 0 {
				t.Fatalf("calls=%d state=%s", calls, raw)
			}
			if !tc.waiting {
				if strings.Contains(string(raw), "tasksAwaitingDecision") || strings.Contains(s.text(), "Awaiting-decision") {
					t.Fatal(s.text())
				}
				return
			}
			if !slices.Equal(summary.Tasks, []string{file}) || len(s.Ready) != 0 || s.Next != nil {
				t.Errorf("lost decision: %s", raw)
			}
			// A new corpus can have independent work and no prior proof.
			fresh := s
			fresh.Tasks++
			fresh.Ready = []string{"docs/adr/ADR-001-export/tasks/T2-preview.md"}
			for _, core := range []bool{false, true} {
				fresh.coreOnly = core
				text := fresh.text()
				if !strings.Contains(text, "Awaiting-decision") || !strings.Contains(text, "T2-preview.md") || !strings.Contains(text, "No exit-0") || strings.Contains(text, "some other way") {
					t.Errorf("fresh corpus hid independent work or guessed its evidence: %s", text)
				}
			}
			// The corpus can already have evidence on unrelated tasks.
			for _, evidence := range []bool{false, true} {
				s.usesLog = evidence
				text := s.text()
				if !strings.Contains(text, "Awaiting-decision") || !strings.Contains(text, "T1-export.md") || strings.Contains(text, "Nothing in the QH corpus is waiting") || strings.Contains(text, "CSV or JSON") {
					t.Errorf("unexpected summary: %s", text)
				}
			}
		})
	}
}
