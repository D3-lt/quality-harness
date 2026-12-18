package next

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
)

// Use the verifier's original pre-lock pass. Simulate a later failure with
// an earlier date so that sorting by date would give the wrong answer.
func historicalRuns(t *testing.T) (task, pass, fail string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "locked-T1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	head, log, found := strings.Cut(strings.ReplaceAll(string(data), "\r\n", "\n"), "## Verification Log\n")
	if !found {
		t.Fatal("missing fixture log")
	}
	pass, _, _ = strings.Cut(log, "\n")
	fail = strings.NewReplacer("2026-08-20", "2026-08-19", "exit 0", "exit 17").Replace(pass)
	return head + "## Verification Log\n", pass + "\n", fail + "\n"
}

func TestLatestAcceptanceReadiness(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-cart")
	other := scanTask(t, root, "ADR-002-invoice")
	path := filepath.Join(dir, "T1-active.md")
	compactFile(t, filepath.Join(dir, "T2-absent.md"), "# T2: Count\n\n**Depends-on:** T1\n\n## Acceptance\n\n```bash\ntrue\n```\n")
	compactFile(t, filepath.Join(other, "T1-active.md"), "# T1: Charge\n\n**Depends-on:** ADR-001/T1\n\n## Acceptance\n\n```bash\ntrue\n```\n")
	// The second record's T2 has no Acceptance and stays stopped.
	task, pass, fail := historicalRuns(t)
	env := corpus.Real{}
	check := func(code int, args ...string) string {
		t.Helper()
		out := Main(MainIn{Env: env, Args: args})
		if out.Code != code || !json.Valid([]byte(out.Stdout)) {
			t.Errorf("%v expected exit %d and JSON, got %+v", args, code, out)
		}
		return strings.TrimSpace(out.Stdout)
	}
	const ref = "ADR-001/T1"
	in := CompletionIn{Env: env, Root: root, Path: path, ID: "T1", Owner: 1, Text: task + pass + fail}
	compactFile(t, path, in.Text)
	problem := CompletionProblem(in)
	if !strings.Contains(problem, "exit 17") || !strings.Contains(problem, "adr-verify") {
		t.Errorf("completion after regression: %q", problem)
	}
	var detail struct {
		State, Action string
		Task          struct {
			Done     bool
			Unproven string
		}
	}
	raw := check(0, root, "--task", ref, "--json")
	if json.Unmarshal([]byte(raw), &detail) != nil || detail.State != "ready" || detail.Action != "inspect_evidence" || detail.Task.Done || detail.Task.Unproven != problem {
		t.Errorf("regressed task: %s", raw)
	}
	const pending = `{"done":0,"blocked":2,"stopped":1,"inspect_evidence":["ADR-001/T1"],"needs_person":[],"review_command":[]}`
	if got := check(0, root, "--brief"); got != pending {
		t.Errorf("brief after regression: %s", got)
	}
	if got := check(3, root, "--task", "ADR-002/T1"); !strings.Contains(got, `"blocked_by": ["ADR-001/T1"]`) {
		t.Errorf("foreign prerequisite: %s", got)
	}
	in.Text += pass
	compactFile(t, path, in.Text)
	if got := CompletionProblem(in); got != "" {
		t.Errorf("restored task: %s", got)
	}
	const restored = `{"done":1,"blocked":0,"stopped":1,"inspect_evidence":[],"needs_person":[],"review_command":["ADR-001/T2","ADR-002/T1"]}`
	if got := check(0, root, "--brief"); got != restored {
		t.Errorf("brief after recovery: %s", got)
	}
	compactFile(t, path, task+fail)
	if got := check(0, root, "--task", ref); !strings.Contains(got, `"action": "review_command"`) {
		t.Errorf("first red: %s", got)
	}
}

func TestLatestAcceptanceEvidence(t *testing.T) {
	task, pass, fail := historicalRuns(t)
	other := strings.Replace(fail, "acceptance-sha256:6", "acceptance-sha256:7", 1)
	legacy := func(row string) string {
		prefix, _, _ := strings.Cut(row, " · acceptance-sha256:")
		return prefix + "\n"
	}
	snapshot := strings.TrimSpace(pass) + " · test-lock-sha256:" + strings.Repeat("a", 64) + " · test-lock-kind:relock\n"
	for _, tc := range []struct{ name, rows, want string }{
		{"different digest", pass + other, ""},
		{"fenced failure", pass + "~~~\n" + fail + "~~~\n", ""},
		{"fenced pass", pass + fail + "~~~\n" + pass + "~~~\n", "exit 17"},
		{"snapshot", pass + fail + snapshot, "exit 17"},
		{"legacy", legacy(pass) + legacy(fail), "exit 17"},
		{"mixed", legacy(pass) + fail, "exit 17"},
		{"legacy recovery", legacy(pass) + legacy(fail) + legacy(pass), ""},
		{"lock still required", strings.ReplaceAll(fail+pass, "2026-08-", "2026-10-"), "first-red test-lock-sha256"},
		{"legacy after modern failure needs lock", strings.ReplaceAll(fail+legacy(pass), "2026-08-", "2026-10-"), "first-red test-lock-sha256"},
		{"legacy cannot waive lock", strings.ReplaceAll(fail+pass+legacy(pass), "2026-08-", "2026-10-"), "first-red test-lock-sha256"},
		{"human stop", pass + fail + "- 2026-08-21 · human-observed · STOP\n", "a human sign-off says stop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CompletionProblem(CompletionIn{Env: corpus.Real{}, Path: "T1.md", ID: "T1", Owner: 1, Text: task + tc.rows})
			if (tc.want == "" && got != "") || !strings.Contains(got, tc.want) {
				t.Errorf("completion problem = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExamplesCannotChangeTaskEvidence(t *testing.T) {
	head, pass, fail := historicalRuns(t)
	check := func(body string) string {
		return CompletionProblem(CompletionIn{Env: corpus.Real{}, Path: "T1.md", ID: "T1", Owner: 1, Text: body})
	}
	stop := head + pass + "- 2026-08-20 · human-observed · STOP\n"
	lockRequired := strings.ReplaceAll(fail+pass, "2026-08-", "2026-10-")
	for _, tc := range []struct{ name, text, want string }{
		{"hidden clearance", stop + "~~~\n" + pass + "~~~\n", "says stop"},
		{"future clearance", stop + strings.Replace(pass, "2026-08-20", "9999-08-20", 1), "says stop"},
		{"hidden approval", "# T1: Inspect\n## Acceptance\nAcceptance is human-observed: inspect\n## Verification Log\n~~~\n- 2026-08-20 · human-observed · approved\n~~~\n", "could not verify completion"},
		{"hidden old red", head + "<!--\n" + fail + "-->\n" + lockRequired, "first-red test-lock-sha256"},
		{"example before initial red", head + "~~~\n" + strings.Replace(pass, "acceptance-sha256:6", "acceptance-sha256:7", 1) + "~~~\n" + fail, "could not verify completion"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := check(tc.text); !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
