package task

import (
	"strings"
	"testing"
)

const planText = "**Proof map:** v1\n" + `
## Goal
Retain order.
## Ordered Steps
1. [S9] Confirm the failing test.
2. [S2] Filter rows.
   Keep the input order.
   ` + "```text\n   3. [S4] example\n   ```" + `
<!--
3. [S91] example
-->
3. [S1] Confirm color. [proof: human: inspect the legend]
4. [S5] Recheck. [proof: acceptance]
## Tests
| Test name | File | Verifies | Covers | Steps |
| --- | --- | --- | --- | --- |
` + "| `TestOrder` | `pkg\\row_test.go` | order | — | S9, S2 |\n" +
	"| `TestFilter` | `pkg/row_test.go` | eligibility | — | S2 |\n" +
	"| `TestColor` | `pkg/ui_test.go` | colors | — | S1 |\n" +
	"| `TestExtra` | `pkg/view_test.go` | extra | — | — |\n" +
	"## Invariants\nUse the input order.\n## Stop Condition\nNo status field.\n"

func TestReadProofMap(t *testing.T) {
	p := ReadProofMap(ProofMapIn{Name: "T1", Text: planText})
	if p.Problem != "" || len(p.Steps) != 4 || p.Goal != "Retain order." || p.Invariants != "Use the input order." || p.Stop != "No status field." {
		t.Fatalf("plan %+v", p)
	}
	if p.Steps[0].ID != "S9" || len(p.Steps[0].Tests) != 1 || p.Steps[2].ID != "S1" || !p.Steps[2].Manual || !p.Steps[3].Manual {
		t.Fatalf("order and barriers %+v", p.Steps)
	}
	s := p.Steps[1]
	if s.ID != "S2" || s.Text != "Filter rows.\n   Keep the input order." || s.Manual || len(s.Tests) != 2 || s.Tests[0].Name != "TestOrder" || s.Tests[0].Rel != "pkg/row_test.go" || s.Tests[1].Name != "TestFilter" {
		t.Fatalf("mapped step %+v", s)
	}
}

func TestReadProofMapRefusesPartialPlans(t *testing.T) {
	for _, edit := range [][2]string{
		{"**Proof map:** v1", ""}, {"v1", "v2"}, {"[S1]", "[S9]"}, {"S9, S2", "S9, S7"},
		{"| Steps |", "| Unknown |"}, {"[S2] Filter rows.\n   Keep the input order.", "[S2] "},
		{"## Goal", "## Goal\n## Goal"}, {"`TestOrder`", "`   `"}, {"`TestOrder`", "Test name: `TestOrder`"},
	} {
		p := ReadProofMap(ProofMapIn{Name: "T1", Text: strings.Replace(planText, edit[0], edit[1], 1)})
		if p.Problem == "" || len(p.Steps) != 0 {
			t.Errorf("partial plan for %q: %+v", edit, p)
		}
	}
}
