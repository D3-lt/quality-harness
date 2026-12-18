package task

import (
	"slices"
	"testing"

	"adrlint/report"
)

func TestLockInputsKeepLogContext(t *testing.T) {
	const pass = "- 2026-12-01 · abcd · exit 0 · `go test`"
	const fail = "- 2026-12-01 · abcd · exit 1 · `go test`"
	log, _, _ := lockInputs(map[string][]string{"Verification Log": {pass, fail, "<!--", pass, "-->", "    " + pass, "```", pass, "```"}})
	if !slices.Equal(log, []string{pass, fail}) {
		t.Fatalf("an example displaced the real run: %q", log)
	}
}

func TestRunnableAcceptanceCannotBecomeHuman(t *testing.T) {
	const text = "# T1: Test\n\n## Acceptance\n\n```bash\necho 'Acceptance is human-observed:'\n```\n"
	r := CheckTask(CheckIn{Name: "T1.md", Text: text, Errors: &report.Findings{}})
	if r.Info == nil || r.Info.Human || r.Info.AccAll == "" {
		t.Fatalf("machine proof lost for runnable fence: %+v", r.Info)
	}
}
