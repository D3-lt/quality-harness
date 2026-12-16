package next

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
)

const runnable = "# T1: Test\n\n## Acceptance\n\n```bash\nset -e\nfirst preview\nsecond line\n```\n"

func compactFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCorpusListsTaskDirectoriesOnce(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-test")
	compactFile(t, filepath.Join(dir, "T1-active.md"), runnable)
	for _, opt := range []string{"--json", "--brief"} {
		env := &countedScan{listings: map[string]int{}, parents: map[string]int{}}
		got := CI(MainIn{Env: env, Args: []string{root, opt}})
		if got.Code != 0 || !strings.Contains(got.Stdout, "T1") || env.parents[dir] != 1 {
			t.Errorf("%s: task listings = %d, want one for a complete answer, exit %d: %s", opt, env.parents[dir], got.Code, got.Stderr)
		}
	}
}

func TestCompactNext(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-test")
	compactFile(t, filepath.Join(dir, "T1-active.md"), runnable)
	compactFile(t, filepath.Join(dir, "T2-absent.md"), "# T2: Check\n\n## Acceptance\n\nAcceptance is human-observed: inspect the output.\n")
	compactFile(t, filepath.Join(dir, "T3.md"), "# T3: Wait\n\n**Depends-on:** T1\n\n## Acceptance\n\n```bash\ntrue\n```\n")
	compactFile(t, filepath.Join(dir, "T4.md"), "# T4: No checks\n")
	compactFile(t, filepath.Join(dir, "T5.md"), "# T5: Acceptance pending\n")
	other := scanTask(t, root, "ADR-002-plan")
	compactFile(t, filepath.Join(other, "T1-active.md"), runnable)
	compactFile(t, filepath.Join(root, "ADR-002-plan.md"), "# ADR-002: Plan\n\n**Status:** Proposed\n")
	in := MainIn{Env: corpus.Real{}, Args: []string{root, "--brief"}}
	const want = `{"done":0,"blocked":1,"stopped":2,"inspect_evidence":["ADR-001/T5","ADR-002/T1"],"needs_person":["ADR-001/T2"],"review_command":["ADR-001/T1"]}`
	if got := Main(in); got.Code != 0 || strings.TrimSpace(got.Stdout) != want || got != CI(in) {
		t.Fatalf("brief %+v, want %s and matching CI", got, want)
	}
	for _, tc := range []struct {
		ref, state, action, field string
		code                      int
	}{
		{"ADR-001/T1", "ready", "review_command", "first preview", 0},
		{"ADR-001/T2", "ready", "needs_person", "human_observed", 0},
		{"ADR-001/T3", "blocked", "", "blocked_by", 3},
		{"ADR-001/T4", "stopped", "", "stopped_by", 3},
		{"ADR-001/T5", "ready", "inspect_evidence", "unproven", 0},
		{"ADR-002/T1", "ready", "inspect_evidence", "Proposed", 0},
	} {
		in.Args = []string{"--task", tc.ref, root, "--json"}
		got := CI(in)
		var d struct{ Ref, State, Action string }
		if got.Code != tc.code || json.Unmarshal([]byte(got.Stdout), &d) != nil || d.Ref != tc.ref ||
			d.State != tc.state || d.Action != tc.action || !strings.Contains(got.Stdout, tc.field) ||
			strings.Contains(got.Stdout, "second line") || got != Main(in) {
			t.Errorf("detail for %s: %+v", tc.ref, got)
		}
	}
}

func TestTaskScope(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-test")
	other := scanTask(t, root, "ADR-002-other")
	compactFile(t, filepath.Join(dir, "T1-active.md"), runnable)
	foreign := filepath.Join(other, "T1-active.md")
	compactFile(t, foreign, "\x00")
	env := &scanReadCounter{calls: map[string]int{}}
	in := MainIn{Env: env, Args: []string{root, "--task", "ADR-001/T1"}}
	if got := CI(in); got.Code != 0 || env.calls[foreign] != 0 || env.calls[filepath.Join(dir, "T1-active.md")] != 1 {
		t.Fatalf("wrong scope: %+v reads %v", got, env.calls)
	}
	in.Args = []string{root, "--brief"}
	if got := CI(in); got.Code != 4 || got.Stdout != "" || !strings.Contains(got.Stderr, "T1-active") {
		t.Errorf("partial brief: %+v", got)
	}
	compactFile(t, foreign, runnable)
	compactFile(t, filepath.Join(dir, "T1-active.md"), strings.Replace(runnable, "## Acceptance", "**Depends-on:** ADR-002/T1\n\n## Acceptance", 1))
	in.Args = []string{root, "--task", "ADR-001/T1"}
	if got := CI(in); got.Code != 3 || !strings.Contains(got.Stdout, "blocked_by") || !strings.Contains(got.Stdout, "ADR-002/T1") {
		t.Errorf("lost foreign dependency: %+v", got)
	}
}

func TestCompactFailures(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-test")
	in := MainIn{Env: corpus.Real{}, Args: []string{root, "--brief"}}
	if got := CI(in); got.Code != 3 || !strings.Contains(got.Stdout, `"review_command":[]`) {
		t.Errorf("no ready tasks: %+v", got)
	}
	check := func(want int, args ...string) {
		t.Helper()
		in.Args = args
		direct, ci := Main(in), CI(in)
		if direct.Code != 1 || ci.Code != want || direct.Stdout != "" || ci.Stdout != "" || ci.Stderr == "" || direct.Stderr == "" {
			t.Errorf("%q: direct %+v, ci %+v", args, direct, ci)
		}
	}
	check(2, "--brief")
	check(2, root, "--brief", "--all")
	check(2, root, "--task", "ADR-001/T1", "--brief")
	check(2, root, "--task")
	check(2, root, "--brief", "--brief")
	for _, bad := range []string{"", "T1", "../ADR-001/T1", "ADR-001/T1\n", "ADR-001/T1/file", "ADR-001/T01 --all", "ADR-001/T", "--all"} {
		check(2, root, "--task", bad)
	}
	check(4, dir, "--brief")
	check(4, root, "--task", "ADR-002/T1")
	check(4, root, "--task", "ADR-001/T3")
	compactFile(t, filepath.Join(dir, "T1-active.md"), runnable)
	compactFile(t, filepath.Join(dir, "T1-copy.md"), runnable)
	check(4, root, "--task", "ADR-001/T1")
	other := scanTask(t, root, "1-other")
	compactFile(t, filepath.Join(other, "T1-active.md"), runnable)
	check(4, root, "--task", "ADR-001/T1")
	check(4, root, "--brief")
}

func TestTaskEvidenceUsesLastUnfencedSections(t *testing.T) {
	r := newRun(corpus.Real{}, "")
	body := runnable + "\n## Acceptance\n\n```bash\nnew preview\n## Verification Log\n```\n"
	got := r.task("T1", "T1.md", body, "", 1, true)
	if deref(got.Acceptance) != "new preview" || got.Unproven != nil || got.StoppedBy != nil {
		t.Fatalf("repeated section or fenced heading: %+v", got)
	}
	got = r.task("T1", "T1.md", body+"\n~~~text\n", "", 1, true)
	if !strings.Contains(deref(got.Unproven), "never closes") {
		t.Fatalf("unclosed fence: %+v", got)
	}
	for _, tc := range []struct {
		status            string
		terminal, stopped bool
	}{
		{"pending", false, false},
		{"cancelled by owner", true, true},
		{"unfamiliar", false, true},
	} {
		got = r.task("T1", "T1.md", "**Status:** "+tc.status+"\n"+body, "", 1, true)
		if (got.TerminalStop != nil) != tc.terminal || (got.StoppedBy != nil) != tc.stopped {
			t.Errorf("%s: %+v", tc.status, got)
		}
	}
}

// Measure parsing in isolation. BenchmarkCorpus includes Git and process startup.
func BenchmarkTaskEvidence(b *testing.B) {
	r := newRun(corpus.Real{}, "")
	body := "# T1: Test\n\n**Status:** pending\n\n## Goal\n\n" +
		strings.Repeat("Check the record and its evidence.\n", 64) + "\n" + runnable
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		got := r.task("T1", "T1.md", body, "", 1, true)
		if got.StoppedBy != nil || deref(got.Acceptance) != "first preview" {
			b.Fatal("did not read the task")
		}
	}
}

type deniedDirectory struct {
	corpus.Real
	path string
}

func (e deniedDirectory) Stat(in corpus.StatIn) (corpus.StatOut, error) {
	if filepath.FromSlash(in.Path) == e.path {
		return corpus.StatOut{}, os.ErrPermission
	}
	return e.Real.Stat(in)
}

func TestCompactPartialRecord(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-test")
	compactFile(t, filepath.Join(dir, "T1-active.md"), runnable)
	hidden := scanTask(t, root, "ADR-002-other")
	for _, deny := range []string{hidden, filepath.Dir(hidden)} {
		env := deniedDirectory{path: deny}
		if got := CI(MainIn{Env: env, Args: []string{root, "--brief"}}); got.Code != 4 || got.Stdout != "" || !strings.Contains(got.Stderr, "ADR-002") {
			t.Errorf("missing record silently dropped for %q: %+v", deny, got)
		}
	}
	owner := filepath.Join(root, "ADR-001-test.md")
	in := MainIn{Env: ciUnreadable{fail: owner}, Args: []string{root, "--task", "ADR-001/T1"}}
	if got := CI(in); got.Code != 4 || got.Stdout != "" || !strings.Contains(got.Stderr, "ADR-001-test") {
		t.Errorf("unreadable owner: %+v", got)
	}
	if err := os.Remove(owner); err != nil {
		t.Fatal(err)
	}
	in.Env = corpus.Real{}
	got := CI(in)
	if got.Code != 0 || !strings.Contains(got.Stdout, "owner_problem") || !strings.Contains(got.Stdout, "inspect_evidence") {
		t.Fatalf("unknown owner treated as a work order: %+v", got)
	}
}
