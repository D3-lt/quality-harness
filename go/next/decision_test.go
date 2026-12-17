package next

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
)

func TestDecisionKeepsOnlyTheAffectedWorkOutOfReady(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-export")
	first := filepath.Join(dir, "T1-active.md")
	second := filepath.Join(dir, "T2-absent.md")
	const choice = "Wait to implement export until the owner chooses CSV or JSON."
	const header = "**Awaiting-decision:** " + choice + "\n"
	task := func(s string) string { return strings.Replace(runnable, "## Acceptance", s+"\n## Acceptance", 1) }
	compactFile(t, first, task(header))
	compactFile(t, second, "# T2: Preview\n\n## Acceptance\n\n```bash\ngo test ./preview\n```\n")
	compactFile(t, filepath.Join(dir, "T3.md"), "# T3: Upload\n\n**Depends-on:** T1\n\n## Acceptance\n\n```bash\ngo test ./upload\n```\n")
	run := func(code int, args ...string) string {
		t.Helper()
		in := MainIn{Env: corpus.Real{}, Args: args}
		out := Main(in)
		if out.Code != code || CI(in) != out {
			t.Errorf("%v expected exit %d and identical CI answer, got %+v", args, code, out)
		}
		return out.Stdout
	}
	// A caller which claims from the full report must get the same answer as the compact reader.
	var report struct {
		Ready, Stopped, Blocked []struct {
			ID       string
			Reason   string   `json:"stopped_by"`
			Blockers []string `json:"blocked_by"`
		}
	}
	raw := run(0, dir, "--json")
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Ready) != 1 || report.Ready[0].ID != "T2" ||
		len(report.Stopped) != 1 || report.Stopped[0].ID != "T1" || !strings.Contains(report.Stopped[0].Reason, choice) ||
		len(report.Blocked) != 1 || report.Blocked[0].ID != "T3" || strings.Join(report.Blocked[0].Blockers, ",") != "T1" {
		t.Errorf("unexpected readiness: %+v", report)
	}
	if got := scanBatch(t, corpus.Real{}, []string{dir})[0]; got.Code != 0 || got.Stdout != raw {
		t.Errorf("batch diverged: %+v", got)
	}
	const waiting = `{"done":0,"blocked":1,"stopped":1,"inspect_evidence":[],"needs_person":[],"review_command":["ADR-001/T2"],"awaiting_decision":["ADR-001/T1"]}`
	if got := strings.TrimSpace(run(0, root, "--brief")); got != waiting {
		t.Errorf("brief = %s, want %s", got, waiting)
	}
	detail := run(3, root, "--task", "ADR-001/T1")
	if !strings.Contains(detail, `"state": "stopped"`) || !strings.Contains(detail, choice) || strings.Contains(detail, `"action"`) {
		t.Errorf("detail lost the question or suggested a command: %s", detail)
	}
	compactFile(t, second, strings.Replace(task(header), "# T1:", "# T2:", 1))
	if got := run(3, root, "--brief"); !strings.Contains(got, `"awaiting_decision":["ADR-001/T1","ADR-001/T2"]`) {
		t.Errorf("missing stopped IDs: %s", got)
	}
	compactFile(t, first, task(""))
	compactFile(t, second, strings.Replace(task(""), "# T1:", "# T2:", 1))
	if got := run(0, root, "--brief"); strings.Contains(got, "awaiting_decision") || !strings.Contains(got, `"review_command":["ADR-001/T1","ADR-001/T2"]`) {
		t.Errorf("a resolved choice still intervenes: %s", got)
	}
}

func TestDecisionDoesNotEmitAnUnaddressableReference(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-export")
	task := "# Task ADR-001-T٣: Export\n\n**Awaiting-decision:** CSV or JSON?\n\n## Acceptance\n\n```bash\npreview\n```\n"
	compactFile(t, filepath.Join(dir, "T3-export.md"), task)
	out := Main(MainIn{Env: corpus.Real{}, Args: []string{root, "--brief"}})
	if out.Code != 1 || out.Stdout != "" || !strings.Contains(out.Stderr, "cannot address") {
		t.Errorf("expected a refusal without a partial brief, got %+v", out)
	}
}

func TestDecisionIsAHeaderAndDoesNotMaskOtherStates(t *testing.T) {
	r := newRun(corpus.Real{}, "")
	const question = "**Awaiting-decision:** Keep the queue or remove it?\n"
	task := func(head string) Info {
		return r.task("T1", "T1.md", strings.Replace(runnable, "## Acceptance", head+"\n## Acceptance", 1), "", 1, true)
	}
	classify := func(inf Info) buckets {
		s := newTaskSet()
		s.set("T1", inf)
		return r.classify(s, "")
	}
	for _, head := range []string{"", "~~~text\n" + question + "~~~\n", "<!--\n" + question + "-->\n", "## Goal\n" + question, "> " + question} {
		if b := classify(task(head)); len(b.ready) != 1 {
			t.Errorf("%q became a decision: %+v", head, b)
		}
	}
	for _, head := range []string{question, "**Status:** pending\n**Owner:** Živilė 🖋\n" + question, "### Context\n" + question, "**Awaiting-decision:**\n**Owner:** team\n"} {
		if b := classify(task(head)); len(b.stopped) != 1 || !strings.Contains(deref(b.stopped[0].StoppedBy), "Awaiting-decision") || strings.Contains(deref(b.stopped[0].StoppedBy), "**Owner:**") {
			t.Errorf("expected a decision stop for %q: %+v", head, b)
		}
	}
	for _, head := range []string{"**Status:** withdrawn\n", "**Blocked-on:** shipment\n"} {
		b := classify(task(head + question))
		if len(b.stopped) != 1 || strings.Contains(deref(b.stopped[0].StoppedBy), "Awaiting-decision") {
			t.Errorf("lost previous stop for %q: %+v", head, b)
		}
	}
	// Old decision headers remain on completed work. Simulate an existing proof
	// at the bucket boundary, without inventing a Verification Log.
	proved := task(question)
	proved.Done = true
	if b := classify(proved); len(b.done) != 1 {
		t.Errorf("decision reopened completed work: %+v", b)
	}
	s := newTaskSet()
	s.set("T1", task("**Depends-on:** T2\n"+question))
	s.set("T2", r.task("T2", "T2.md", runnable, "", 1, true))
	if b := r.classify(s, ""); len(b.blocked) != 1 || b.blocked[0].ID != "T1" || len(b.ready) != 1 || b.ready[0].ID != "T2" {
		t.Errorf("asked before prerequisite: %+v", b)
	}
}

// Include the status common on older tasks and a body much larger than the header.
func BenchmarkTaskDecision(b *testing.B) {
	r := newRun(corpus.Real{}, "")
	text := "# T1: Test\n\n**Status:** pending\n**Awaiting-decision:** CSV or JSON?\n\n## Goal\n\n" +
		strings.Repeat("Check the record and its evidence.\n", 64) + "\n" + runnable
	b.ReportAllocs()
	b.SetBytes(int64(len(text)))
	for b.Loop() {
		got := r.task("T1", "T1.md", text, "", 1, true)
		if got.decision == nil || got.StoppedBy != nil {
			b.Fatal("did not read choice or status")
		}
	}
}
